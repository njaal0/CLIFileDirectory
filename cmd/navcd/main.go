package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/njaal0/CLIFileDirectory/internal/state"
	"github.com/njaal0/CLIFileDirectory/internal/ui"
)

// version is set when building a release.
var version string

const usage = `navcd — browse your filesystem and cd into the folder you end on.

Usage:
  navcd [dir]                Browse (starting in dir), cd on quit
  navcd <name>               Go straight to a bookmark or recent folder by name

Options:
  --setup [shell]            Add navcd to your shell (zsh, bash, fish).
                             The first time you run navcd, it offers to do this.
  --uninstall [shell]        Remove navcd from your shell
  --init <shell>             Print the shell function instead of adding it
  --version                  Print the version
  --help                     Show this help

Environment:
  VISUAL, EDITOR             The editor that e opens
  NAVCD_THEME                light or dark, if the colors don't suit your terminal

Inside the browser press ? for all keybindings.
`

func main() {
	os.Exit(run(os.Args[1:]))
}

// run handles options. They all start with a dash, so that any other word can
// be the name of a folder.
func run(args []string) int {
	store := state.DefaultStore()
	if len(args) == 0 || !strings.HasPrefix(args[0], "-") {
		return runBrowser(store, args)
	}
	switch args[0] {
	case "--setup":
		return runSetup(store, args[1:])
	case "--uninstall":
		return runUninstall(store, args[1:])
	case "--init":
		return runInit(args[1:])
	case "--version":
		fmt.Println("navcd", currentVersion())
		return 0
	case "-h", "--help":
		fmt.Print(usage)
		return 0
	}
	fmt.Fprintf(os.Stderr, "navcd: unknown option %s (see navcd --help)\n", args[0])
	return 1
}

func now() time.Time { return time.Now() }

func printError(err error) { fmt.Fprintln(os.Stderr, "navcd:", err) }

func runBrowser(store *state.Store, args []string) int {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "navcd: cannot get working directory:", err)
		return 1
	}
	startPath, query := cwd, ""

	// Joining the words lets folder names with spaces work without quotes.
	if target := strings.Join(args, " "); target != "" {
		p, err := filepath.Abs(expandHome(target))
		if err != nil {
			printError(err)
			return 1
		}
		if isDir(p) {
			startPath = p
		} else if looksLikePath(target) {
			fmt.Fprintf(os.Stderr, "navcd: %s is not a directory\n", target)
			return 1
		} else {
			query = target
		}
	}

	direct := runDirectly()
	ready := direct && offerSetup(store)

	if query != "" {
		path, err := findSaved(store, query, cwd)
		if err != nil {
			printError(err)
			return 1
		}
		fmt.Fprintln(os.Stderr, "→", tildify(path))
		return arrive(store, path, cwd, direct, ready)
	}

	ui.DetectTheme()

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
		printError(err)
		return 1
	}

	if m, ok := finalModel.(*ui.Model); ok && m.ShouldPrintPath {
		return arrive(store, m.CurrentPath, cwd, direct, ready)
	}
	return 0
}

// findSaved returns the saved folder that best matches query. The current
// folder only counts if nothing else matches.
func findSaved(store *state.Store, query, cwd string) (string, error) {
	places, err := store.Load()
	if err != nil {
		return "", err
	}
	best := ""
	for _, path := range places.Match(query, now()) {
		if (best == "" || best == cwd) && isDir(path) {
			best = path
		}
	}
	if best == "" {
		return "", fmt.Errorf("no folder here, bookmark or recent folder matches %q", query)
	}
	return best, nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// looksLikePath tells a mistyped path from the name of a saved folder.
func looksLikePath(s string) bool {
	return strings.ContainsRune(s, filepath.Separator) || strings.HasPrefix(s, "~") || s == "." || s == ".."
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
