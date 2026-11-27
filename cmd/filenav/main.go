package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/njaal0/CLIFileDirectory/internal/shell"
	"github.com/njaal0/CLIFileDirectory/internal/ui"
)

const usage = `filenav — browse your filesystem and cd into the folder you end on.

Usage:
  navcd [dir]               Browse (starting in dir), cd on quit  ← use this
  filenav install [shell]   Add the navcd command to your shell (zsh, bash, fish)
  filenav uninstall [shell] Remove the navcd command from your shell
  filenav init <shell>      Print the navcd function instead of installing it
  filenav [dir]             Run the browser directly; prints the final path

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
	if len(args) > 0 {
		p, err := filepath.Abs(expandHome(args[0]))
		if err == nil {
			if info, statErr := os.Stat(p); statErr == nil && info.IsDir() {
				startPath = p
			} else {
				fmt.Fprintf(os.Stderr, "filenav: %s is not a directory\n", args[0])
				return 1
			}
		}
	}

	// The UI draws on stderr so stdout carries only the final path, which the
	// navcd shell function captures.
	program := tea.NewProgram(
		ui.NewModel(startPath),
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
		fmt.Println(m.CurrentPath)
	}
	return 0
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
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	if strings.Contains(p, string(filepath.Separator)+"go-build") {
		return "", fmt.Errorf("filenav is running from a temporary `go run` build; install it first with `go install ./cmd/filenav`")
	}
	return p, nil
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
