package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/charmbracelet/x/term"
	"github.com/njaal0/CLIFileDirectory/internal/paths"
	"github.com/njaal0/CLIFileDirectory/internal/shell"
	"github.com/njaal0/CLIFileDirectory/internal/state"
)

// subshellEnv is set in shells started by openShell.
const subshellEnv = "NAVCD_SUBSHELL"

// runDirectly reports whether the user started the program itself. The shell
// function captures stdout, so then it isn't a terminal.
func runDirectly() bool {
	return term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd())
}

// offerSetup offers to add the shell function if it's missing. It reports
// whether new shells will have it. Nothing is changed without a yes, and a no
// is remembered.
func offerSetup(store *state.Store) bool {
	sh := shell.Detect()
	if !slices.Contains(shell.Supported, sh) {
		return false
	}
	bin, err := binaryPath()
	if err != nil {
		return false // a temporary build
	}
	installed, err := shell.Installed(sh, bin)
	if err != nil {
		printError(err)
		return false
	}
	if installed {
		return true
	}
	settings, err := store.LoadSettings()
	if err != nil || settings.SetupDeclined {
		return false // the app shows the error
	}
	config, err := shell.ConfigFile(sh)
	if err != nil {
		printError(err)
		return false
	}

	fmt.Fprintln(os.Stderr, "Welcome to navcd! To change your terminal's folder, it needs a small")
	fmt.Fprintf(os.Stderr, "function in %s. You only need to do this once.\n\n", paths.Tildify(config))
	yes, err := confirm(os.Stdin, os.Stderr, "Add it now? [Y/n] ")
	if err != nil {
		return false // no answer, so ask again next time
	}
	if !yes {
		if err := store.UpdateSettings(func(s *state.Settings) { s.SetupDeclined = true }); err != nil {
			printError(err)
		}
		return false
	}
	return setUp(sh, bin) == nil
}

// confirm asks until it gets a yes or a no. Just pressing Enter means yes. It
// reads one byte at a time, to leave anything typed after that for the app.
func confirm(in io.Reader, out io.Writer, question string) (bool, error) {
	for {
		fmt.Fprint(out, question)
		var line []byte
		for b := make([]byte, 1); ; {
			if _, err := io.ReadFull(in, b); err != nil {
				return false, err
			}
			if b[0] == '\n' {
				break
			}
			line = append(line, b[0])
		}
		switch strings.ToLower(strings.TrimSpace(string(line))) {
		case "", "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		}
	}
}

// setUp adds or updates the shell function and tells the user about it.
func setUp(sh, bin string) error {
	res, err := shell.Install(sh, bin)
	if err != nil {
		err = fmt.Errorf("setup failed: %w", err)
		printError(err)
		return err
	}
	verb := "Added"
	if res.Updated {
		verb = "Updated"
	}
	fmt.Fprintf(os.Stderr, "✓ %s navcd in %s\n", verb, paths.Tildify(res.ConfigFile))
	if res.LegacyLine > 0 {
		fmt.Fprintf(os.Stderr, "  note: an older hand-written navcd() is on line %d of that file.\n", res.LegacyLine)
		fmt.Fprintln(os.Stderr, "        The new one overrides it, but you can delete the old one.")
	}
	return nil
}

// arrive takes the user to path, and remembers it. Failing to remember it
// mustn't stop that.
func arrive(store *state.Store, path, cwd string, direct, ready bool) int {
	if err := store.RecordVisit(path, now()); err != nil {
		printError(err)
	}
	switch {
	case !direct:
		fmt.Println(path) // the shell function takes it from here
	case path == cwd:
		// Already there.
	case !ready:
		fmt.Println(path)
		if slices.Contains(shell.Supported, shell.Detect()) {
			fmt.Fprintln(os.Stderr, "To let navcd change your terminal's folder, run: navcd --setup")
		} else {
			fmt.Fprintln(os.Stderr, "navcd can only change the folder in", strings.Join(shell.Supported, ", "))
		}
	case os.Getenv(subshellEnv) != "":
		// We've already started a new shell, and it doesn't have the function
		// either. Another one inside it wouldn't help.
		fmt.Println(path)
		fmt.Fprintln(os.Stderr, "This shell hasn't loaded the navcd function. Try opening a new terminal.")
	default:
		if err := openShell(path); err != nil {
			fmt.Println(path)
			printError(err)
			return 1
		}
	}
	return 0
}

// openShell replaces this program with a new shell in dir. The shell we were
// started from can't be moved, and hasn't loaded the function yet, but the new
// one has. From there on, navcd changes folder the normal way.
func openShell(dir string) error {
	path, err := exec.LookPath(os.Getenv("SHELL"))
	if err != nil {
		return err
	}
	if err := os.Chdir(dir); err != nil {
		return err
	}
	args := []string{filepath.Base(path)}
	if args[0] == "bash" && runtime.GOOS == "darwin" {
		args = append(args, "-l") // reads .bash_profile, see shell.ConfigFile
	}
	os.Setenv("PWD", dir) // keeps the path as it was chosen, links included
	os.Setenv(subshellEnv, "1")
	fmt.Fprintf(os.Stderr, "→ %s (in a new shell, just this once)\n", paths.Tildify(dir))
	if err := syscall.Exec(path, args, os.Environ()); err != nil {
		return fmt.Errorf("can't start a new shell: %w", err)
	}
	return nil
}

// ── options ─────────────────────────────────────────────────────────────

func shellArg(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return shell.Detect()
}

func runSetup(store *state.Store, args []string) int {
	sh := shellArg(args)
	bin, err := binaryPath()
	if err != nil {
		printError(err)
		return 1
	}
	if setUp(sh, bin) != nil {
		return 1
	}
	if err := store.UpdateSettings(func(s *state.Settings) { s.SetupDeclined = false }); err != nil {
		printError(err)
	}
	fmt.Fprintln(os.Stderr, "\nOpen a new terminal, then type: navcd")
	return 0
}

func runUninstall(store *state.Store, args []string) int {
	path, removed, err := shell.Uninstall(shellArg(args))
	if err != nil {
		printError(fmt.Errorf("uninstall failed: %w", err))
		return 1
	}
	// Don't offer to add it right back.
	if err := store.UpdateSettings(func(s *state.Settings) { s.SetupDeclined = true }); err != nil {
		printError(err)
	}
	if !removed {
		fmt.Fprintf(os.Stderr, "Nothing to remove: navcd didn't add anything to %s\n", paths.Tildify(path))
		return 0
	}
	fmt.Fprintf(os.Stderr, "✓ Removed navcd from %s (open a new terminal for it to take effect)\n", paths.Tildify(path))
	return 0
}

func runInit(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: navcd --init <zsh|bash|fish>")
		return 1
	}
	bin, err := binaryPath()
	if err != nil {
		printError(err)
		return 1
	}
	snippet, err := shell.Snippet(args[0], bin)
	if err != nil {
		printError(err)
		return 1
	}
	fmt.Println(snippet)
	return 0
}

// ── finding the program ─────────────────────────────────────────────────

func binaryPath() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	if strings.Contains(p, string(filepath.Separator)+"go-build") {
		return "", errors.New("this is a temporary `go run` build; install navcd first with ./install.sh")
	}
	return stablePath(p), nil
}

// stablePath prefers the navcd on PATH if it's the same program as exe.
// Homebrew keeps each version in a folder of its own and puts a link to the
// current one on PATH, so only the link still works after an upgrade.
func stablePath(exe string) string {
	found, err := exec.LookPath("navcd")
	if err != nil || !filepath.IsAbs(found) {
		return exe
	}
	a, errA := os.Stat(found)
	b, errB := os.Stat(exe)
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		return exe
	}
	return found
}
