package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/njaal0/CLIFileDirectory/internal/shell"
	"github.com/njaal0/CLIFileDirectory/internal/state"
	"github.com/njaal0/CLIFileDirectory/internal/ui"
)

// version is set when building a release.
var version string

const usage = `filenav — browse your filesystem and cd into the folder you end on.

Usage:
  navcd [dir]               Browse (starting in dir), cd on quit  ← use this
  navcd <name>              Go straight to a bookmark or recent folder by name
  filenav install [shell]   Add the navcd command to your shell (zsh, bash, fish)
  filenav uninstall [shell] Remove the navcd command from your shell
  filenav init <shell>      Print the navcd function instead of installing it
  filenav [dir]             Run the browser directly; prints the final path
  filenav --version         Print the version

Inside the browser press ? for all keybindings.
`

func main() {
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "install":
			os.Exit(runInstall(args[1:]))
		case "uninstall":
			os.Exit(runUninstall(args[1:]))
		case "init":
			os.Exit(runInit(args[1:]))
		case "--version":
			fmt.Println("filenav", currentVersion())
			return
		case "-h", "--help", "help":
			fmt.Fprint(os.Stderr, usage)
			return
		}
	}
	os.Exit(runBrowser(args))
}

func runBrowser(args []string) int {
	startPath, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "filenav: cannot get working directory:", err)
		return 1
	}
	store := state.DefaultStore()

	// Joining the words lets folder names with spaces work without quotes.
	if target := strings.Join(args, " "); target != "" {
		p, err := filepath.Abs(expandHome(target))
		if err != nil {
			fmt.Fprintln(os.Stderr, "filenav:", err)
			return 1
		}
		if isDir(p) {
			startPath = p
		} else if looksLikePath(target) {
			fmt.Fprintf(os.Stderr, "filenav: %s is not a directory\n", target)
			return 1
		} else {
			return jump(store, target, startPath)
		}
	}

	// The UI draws on stderr so stdout carries only the final path, which the
	// navcd shell function captures.
	program := tea.NewProgram(
		ui.NewModel(startPath, store),
		tea.WithInput(os.Stdin),
		tea.WithOutput(os.Stderr),
		tea.WithAltScreen(),
	)

	finalModel, err := program.Run()
	if err != nil {
		fmt.Fprintln(os.Stderr, "filenav:", err)
		return 1
	}

	if m, ok := finalModel.(*ui.Model); ok && m.ShouldPrintPath {
		finish(store, m.CurrentPath)
	}
	return 0
}

// jump goes to the saved folder that best matches query, without opening the
// browser. The current folder only counts if nothing else matches.
func jump(store *state.Store, query, cwd string) int {
	places, err := store.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "filenav:", err)
		return 1
	}
	best := ""
	for _, path := range places.Match(query, time.Now()) {
		if (best == "" || best == cwd) && isDir(path) {
			best = path
		}
	}
	if best == "" {
		fmt.Fprintf(os.Stderr, "filenav: no folder here, bookmark or recent folder matches %q\n", query)
		return 1
	}
	fmt.Fprintln(os.Stderr, "→", tildify(best))
	finish(store, best)
	return 0
}

// finish prints the path for the shell function to cd into, and remembers it.
// Failing to remember it mustn't stop the cd.
func finish(store *state.Store, path string) {
	fmt.Println(path)
	if err := store.RecordVisit(path, time.Now()); err != nil {
		fmt.Fprintln(os.Stderr, "filenav:", err)
	}
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// looksLikePath tells a mistyped path from the name of a saved folder.
func looksLikePath(s string) bool {
	return strings.ContainsRune(s, filepath.Separator) || strings.HasPrefix(s, "~") || s == "." || s == ".."
}

func shellArg(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return shell.Detect()
}

func binaryPath() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	if strings.Contains(p, string(filepath.Separator)+"go-build") {
		return "", fmt.Errorf("filenav is running from a temporary `go run` build; install it first with `go install ./cmd/filenav`")
	}
	return stablePath(p), nil
}

// stablePath prefers the filenav on PATH if it's the same program as exe.
// Homebrew keeps each version in a folder of its own and puts a link to the
// current one on PATH, so only the link still works after an upgrade.
func stablePath(exe string) string {
	found, err := exec.LookPath("filenav")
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

func currentVersion() string {
	if version != "" {
		return version
	}
	// Set by `go install …@version`.
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(unknown)"
}

func runInstall(args []string) int {
	sh := shellArg(args)
	bin, err := binaryPath()
	if err != nil {
		fmt.Fprintln(os.Stderr, "filenav:", err)
		return 1
	}

	res, err := shell.Install(sh, bin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "filenav: install failed:", err)
		return 1
	}

	verb := "Added"
	if res.Updated {
		verb = "Updated"
	}
	fmt.Fprintf(os.Stderr, "✓ %s the navcd command in %s\n", verb, tildify(res.ConfigFile))
	if res.LegacyLine > 0 {
		fmt.Fprintf(os.Stderr, "  note: an older hand-written navcd() is on line %d of that file.\n", res.LegacyLine)
		fmt.Fprintln(os.Stderr, "        The new one overrides it, but you can delete the old one.")
	}
	if sh == "fish" {
		fmt.Fprintln(os.Stderr, "\nOpen a new terminal (or run `exec fish`), then type: navcd")
	} else {
		fmt.Fprintf(os.Stderr, "\nOpen a new terminal (or run `source %s`), then type: navcd\n", tildify(res.ConfigFile))
	}
	return 0
}

func runUninstall(args []string) int {
	sh := shellArg(args)
	path, removed, err := shell.Uninstall(sh)
	if err != nil {
		fmt.Fprintln(os.Stderr, "filenav: uninstall failed:", err)
		return 1
	}
	if !removed {
		fmt.Fprintf(os.Stderr, "Nothing to remove: no managed navcd found in %s\n", tildify(path))
		return 0
	}
	fmt.Fprintf(os.Stderr, "✓ Removed navcd from %s (open a new terminal for it to take effect)\n", tildify(path))
	return 0
}

func runInit(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: filenav init <zsh|bash|fish>")
		return 1
	}
	bin, err := binaryPath()
	if err != nil {
		fmt.Fprintln(os.Stderr, "filenav:", err)
		return 1
	}
	snippet, err := shell.Snippet(args[0], bin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "filenav:", err)
		return 1
	}
	fmt.Println(snippet)
	return 0
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

func tildify(p string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home) {
		return "~" + p[len(home):]
	}
	return p
}
