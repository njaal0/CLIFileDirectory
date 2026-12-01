#!/usr/bin/env python3
"""Tests release archives the way users meet them, in real terminals.

    test/e2e.py <folder with archives and checksums.txt> [--require tool,tool]

It installs navcd with install.sh, and then runs it in each shell that's
available. Everything happens in temporary home folders. Tests that need a
missing tool are skipped, unless the tool is listed after --require.
"""

import argparse
import fcntl
import os
import pty
import re
import select
import shutil
import signal
import struct
import subprocess
import sys
import tempfile
import termios
import time
import traceback
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
MAC = sys.platform == "darwin"
PATH = "/usr/local/bin:/usr/bin:/bin"
TIMEOUT = 20
KEYS = {"right": b"\x1b[C", "enter": b"\r", "ctrl+c": b"\x03"}
APP = b"cd & quit"  # shown at the bottom of the app

failures = []


section = ""


def start(name):
    global section
    section = name
    print(name, flush=True)


def check(what, ok, details=""):
    print(("  ok    " if ok else "  FAIL  ") + what, flush=True)
    if not ok:
        failures.append(what)
        if isinstance(details, bytes):
            details = details.decode(errors="replace")
        # Leave out colors and cursor movements, which make it unreadable.
        details = re.sub(r"\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\\\)", "", str(details))
        details = "".join(c for c in details if c == "\n" or c.isprintable())[-1500:]
        print("        " + details)
        annotate(f"{section}: {what}", details)


def annotate(title, details):
    """Shows a failure on the summary page in GitHub Actions."""
    if os.environ.get("GITHUB_ACTIONS") == "true":
        text = f"{title}\n{details}".replace("%", "%25").replace("\r", "%0D").replace("\n", "%0A")
        print(f"::error title=e2e::{text}", flush=True)


def attempt(test, *args):
    """Runs a test. If it crashes, the others are still run."""
    try:
        test(*args)
    except Exception:
        check(f"{test.__name__} crashed", False, traceback.format_exc())


def base_env(home, shell, path=PATH, **extra):
    env = {
        "HOME": str(home), "PWD": str(home), "SHELL": shell, "PATH": path,
        "TERM": "xterm-256color", "LANG": "C.UTF-8" if not MAC else "en_US.UTF-8",
        "BASH_SILENCE_DEPRECATION_WARNING": "1",
    }
    for name in ("DISPLAY", "XAUTHORITY"):
        if name in os.environ:
            env[name] = os.environ[name]
    env.update(extra)
    return env


class Terminal:
    """A program in a terminal that answers questions like a real one."""

    def __init__(self, args, env, background="0000/0000/0000"):
        self.background = background.encode()
        self.out = b""
        self.home = env["HOME"]
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            try:
                os.chdir(env["PWD"])
                fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", 24, 120, 0, 0))
                os.execve(args[0], args, env)
            finally:
                os._exit(127)

    def read(self, seconds):
        end = time.time() + seconds
        while time.time() < end:
            if not select.select([self.fd], [], [], 0.05)[0]:
                continue
            try:
                data = os.read(self.fd, 65536)
            except OSError:
                return False
            if not data:
                return False
            self.out += data
            for question, answer in (
                (b"\x1b]11;?", b"\x1b]11;rgb:" + self.background + b"\x1b\\"),
                (b"\x1b[6n", b"\x1b[1;1R"),
                (b"\x1b[c", b"\x1b[?62c"),
                (b"\x1b[0c", b"\x1b[?62c"),
            ):
                if question in data:
                    os.write(self.fd, answer)
        return True

    def wait(self, text):
        end = time.time() + TIMEOUT
        while text not in self.out and time.time() < end and self.read(0.1):
            pass
        return text in self.out

    def send(self, keys, expect):
        """Sends keys, and returns whether expect is shown after that."""
        self.read(0.2)
        self.out = b""
        os.write(self.fd, KEYS.get(keys) or keys.encode())
        return self.wait(expect)

    def ask(self, command):
        """Runs a command in the shell and returns its output. It goes through
        a file, so it doesn't matter how the shell draws its prompt.

        A shell that's starting can lose some of what's typed, and then runs
        something else. So the answer only counts if both markers around it
        are there. If not, the command is run again, so it must be safe to
        repeat."""
        answer = Path(self.home, "answer")
        for n in range(5):
            answer.unlink(missing_ok=True)
            begin, end = f"begin-{n}", f"end-{n}"
            if n > 0:
                os.write(self.fd, b"\x03\x15")  # stop what's running and clear the line
                self.read(0.5)
            os.write(self.fd, (
                f"echo {begin} > ~/answer.tmp && {command} >> ~/answer.tmp && "
                f"echo {end} >> ~/answer.tmp; mv ~/answer.tmp ~/answer\r"
            ).encode())
            deadline = time.time() + 4
            while time.time() < deadline:
                self.read(0.1)
                if answer.exists():
                    lines = answer.read_text().splitlines()
                    if len(lines) >= 2 and lines[0] == begin and lines[-1] == end:
                        return "\n".join(lines[1:-1])
                    break
        return "(no answer)"

    def close(self):
        try:
            os.kill(self.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        os.close(self.fd)
        os.waitpid(self.pid, 0)


def install(dist, home, shell, **extra):
    """Pipes install.sh into sh, as the README says, without Go on PATH."""
    return subprocess.run(
        ["/bin/sh"], input=(ROOT / "install.sh").read_bytes(), cwd=home, capture_output=True,
        env=base_env(home, shell, NAVCD_DOWNLOAD_URL=f"file://{dist}", **extra),
    )


def config_file(home, shell):
    return {
        "zsh": home / ".zshrc",
        "bash": home / (".bash_profile" if MAC else ".bashrc"),
        "fish": home / ".config/fish/functions/navcd.fish",
    }[shell]


def test_install(tmp, dist, shells):
    start("install.sh")
    for name, path in shells.items():
        home = tmp / f"install-{name}"
        home.mkdir()
        result = install(dist, home, path)
        program = home / ".local/bin/navcd"
        check(f"installs for {name}", result.returncode == 0 and program.exists(), result.stderr)
        config = config_file(home, name)
        check(f"sets up {name}", config.exists() and str(program) in config.read_text())

    home, broken = tmp / "install-broken", tmp / "broken"
    home.mkdir()
    shutil.copytree(dist, broken)
    for archive in broken.glob("*.tar.gz"):
        with archive.open("ab") as f:
            f.write(b"x")
    result = install(broken, home, "/bin/bash")
    check("refuses a download that doesn't match its checksum",
          result.returncode != 0 and b"checksum" in result.stderr and not any(home.iterdir()), result.stderr)


def start_shell(name, path, home, program_dir):
    args = [path] + (["-l"] if MAC and name == "bash" else [])
    return Terminal(args, base_env(home, path, path=f"{program_dir}:{PATH}"))


def test_first_run(tmp, program, name, path):
    start(f"first run in {name}")
    home = tmp / f"first-{name}"
    (home / "folder").mkdir(parents=True)
    config = config_file(home, name)
    original = None
    if name != "fish":
        original = "export MINE=1\n"
        config.write_text(original)

    def unchanged():
        return (config.read_text() if config.exists() else None) == original

    t = start_shell(name, path, home, program.parent)
    level = int(t.ask("echo $SHLVL"))
    check("asks before changing anything", t.send("navcd\r", b"Add it now?") and unchanged(), t.out)
    check("opens after Enter", t.send("enter", APP), t.out)
    check("goes into a folder", t.send("right", b"empty folder"), t.out)
    check("opens a new shell", t.send("q", b"just this once"), t.out)
    where = t.ask("pwd")
    check("which is in the chosen folder", where == os.path.realpath(home / "folder") or where == str(home / "folder"), where)
    kind = t.ask("type navcd")
    check("and has the navcd function", "function" in kind, kind)
    new_level = t.ask("echo $SHLVL")
    check("one level down", new_level == str(level + 1), f"{level} -> {new_level}")

    check("opens again", t.send("navcd ..\r", APP), t.out)
    t.send("q", b"\x1b[?1049l")
    where = t.ask("pwd")
    check("now changes folder directly", where in (str(home), os.path.realpath(home)) and t.ask("echo $SHLVL") == new_level, where)
    t.send("navcd folder\r", APP)
    t.send("q", b"\x1b[?1049l")
    version = t.ask("navcd --version")
    check("options work through the function", version.startswith("navcd "), version)
    t.ask("navcd --uninstall")
    check("uninstall restores the config", unchanged(), config.read_text() if config.exists() else "no file")
    t.close()

    home = tmp / f"declined-{name}"
    (home / "folder").mkdir(parents=True)
    config = config_file(home, name)
    if original is not None:
        config.write_text(original)
    t = start_shell(name, path, home, program.parent)
    t.ask("pwd")
    t.send("navcd\r", b"Add it now?")
    t.send("n\r", APP)
    t.send("right", b"empty folder")
    check("after a no, explains how to set it up later", t.send("q", b"navcd --setup") and unchanged(), t.out)
    t.ask("pwd")
    check("and doesn't ask again", t.send("navcd\r", APP) and b"Add it now?" not in t.out, t.out)
    t.close()


def open_app(home, folder, program, background="0000/0000/0000", **extra):
    """Starts the app like the shell function does, with stdout captured."""
    command = '/bin/sh -c \'dir="$("$0" "$1")"; echo "result=[$dir]"\' "$0" "$1"'
    t = Terminal(["/bin/sh", "-c", command, str(program), str(folder)],
                 base_env(home, "/bin/sh", **extra), background)
    return t, t.wait(APP)


def test_theme(tmp, program):
    start("theme")
    home = tmp / "theme"
    home.mkdir()
    (home / "file").touch()
    light, dark = b"38;5;61m", b"38;5;63m"  # the accent color, last in its style
    for what, background, extra, want, other in (
        ("a dark terminal", "0000/0000/0000", {}, dark, light),
        ("a light terminal", "ffff/ffff/ffff", {}, light, dark),
        ("NAVCD_THEME", "0000/0000/0000", {"NAVCD_THEME": "light"}, light, dark),
    ):
        t, opened = open_app(home, home, program, background, **extra)
        out = t.out
        check(f"follows {what}", opened and want in out and other not in out, out)
        t.send("q", b"result=[")
        t.wait(b"]")
        result = re.search(rb"result=\[(.*?)\]", t.out)
        check("  and only prints the folder", bool(result) and result.group(1) == str(home).encode(), t.out)
        t.close()


def test_trash(tmp, program):
    start("trash, with trash-cli")
    home = tmp / "trash"
    work = home / "work"
    work.mkdir(parents=True)
    name = "100% blåbær + mer.txt"
    (work / name).write_text("content")
    t, _ = open_app(home, work, program)
    t.send("d", b"to Trash?")
    check("deletes", t.send("y", b"u undoes") and not (work / name).exists(), t.out)
    t.close()

    env = base_env(home, "/bin/sh")
    listed = subprocess.run(["trash-list"], env=env, capture_output=True, text=True)
    check("trash-cli finds the original path", str(work / name) in listed.stdout, listed.stdout + listed.stderr)
    restored = subprocess.run(["trash-restore"], cwd=work, env=env, input="0\n", capture_output=True, text=True)
    check("trash-cli restores it", (work / name).exists() and (work / name).read_text() == "content",
          restored.stdout + restored.stderr)


def test_clipboard(tmp, program):
    start("clipboard, with xclip")
    home = tmp / "clipboard"
    home.mkdir()
    (home / "blåbær.txt").touch()
    t, _ = open_app(home, home, program)
    check("copies without waiting for xclip", t.send("y", b"copied "), t.out)
    result = subprocess.run(["xclip", "-selection", "clipboard", "-o"], capture_output=True, text=True, timeout=TIMEOUT)
    check("has the right path", result.stdout == str(home / "blåbær.txt"), result.stdout + result.stderr)
    t.send("ctrl+c", b"result=[]")
    t.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("dist", type=Path)
    parser.add_argument("--require", default="", help="tools that must be available, separated by commas")
    args = parser.parse_args()
    dist = args.dist.resolve()

    missing = [tool for tool in args.require.split(",") if tool and not shutil.which(tool, path=PATH)]
    if missing:
        sys.exit("missing: " + ", ".join(missing))
    shells = {}
    for name in ("bash", "zsh", "fish"):
        path = shutil.which(name, path=PATH)
        if path:
            shells[name] = path
        else:
            print(f"skipping {name}: not installed")

    tmp = Path(os.path.realpath(tempfile.mkdtemp(prefix="navcd-e2e-")))
    try:
        attempt(test_install, tmp, dist, shells)
        program = tmp / "install-bash/.local/bin/navcd"
        if not program.exists():
            sys.exit("install.sh failed, so there's nothing more to test")
        for name, path in shells.items():
            attempt(test_first_run, tmp, program, name, path)
        attempt(test_theme, tmp, program)
        if not MAC and shutil.which("trash-restore", path=PATH):
            attempt(test_trash, tmp, program)
        else:
            print("skipping trash: needs Linux and trash-cli")
        if not MAC and os.environ.get("DISPLAY") and shutil.which("xclip", path=PATH):
            attempt(test_clipboard, tmp, program)
        else:
            print("skipping clipboard: needs Linux, a display and xclip")
    finally:
        shutil.rmtree(tmp, ignore_errors=True)

    if failures:
        sys.exit(f"\n{len(failures)} failed")
    print("\nall passed")


if __name__ == "__main__":
    main()
