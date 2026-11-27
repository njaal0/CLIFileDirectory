// Package shell installs the `navcd` shell function.
//
// A program can't change its parent shell's working directory, so `navcd` has
// to be a shell function that runs filenav and cd's into the path it prints.
// This package writes that function into the user's shell config so nobody has
// to edit it by hand.
package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

const (
	beginMarker = "# >>> navcd (managed by `filenav install`) >>>"
	endMarker   = "# <<< navcd <<<"
)

// Supported lists the shells filenav can install into.
var Supported = []string{"zsh", "bash", "fish"}

// Detect returns the user's shell name based on $SHELL.
func Detect() string {
	return filepath.Base(os.Getenv("SHELL"))
}

// Snippet returns the navcd function for the given shell, calling the
// filenav binary at binPath.
func Snippet(shellName, binPath string) (string, error) {
	q := quote(binPath, shellName == "fish")
	switch shellName {
	case "zsh", "bash":
		return fmt.Sprintf(`navcd() {
  local dir
  dir="$(command %s "$@")" || return
  if [ -n "$dir" ] && [ -d "$dir" ]; then
    cd -- "$dir"
  fi
}`, q), nil
	case "fish":
		return fmt.Sprintf(`function navcd
    set -l dir (command %s $argv)
    or return
    if test -n "$dir"; and test -d "$dir"
        cd -- $dir
    end
end`, q), nil
	}
	return "", fmt.Errorf("unsupported shell %q (supported: %s)", shellName, strings.Join(Supported, ", "))
}

// ConfigFile returns the file the navcd function is written to.
func ConfigFile(shellName string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch shellName {
	case "zsh":
		if zdot := os.Getenv("ZDOTDIR"); zdot != "" {
			return filepath.Join(zdot, ".zshrc"), nil
		}
		return filepath.Join(home, ".zshrc"), nil
	case "bash":
		// Terminal apps on macOS start bash as a login shell, which reads
		// .bash_profile rather than .bashrc.
		if runtime.GOOS == "darwin" {
			return filepath.Join(home, ".bash_profile"), nil
		}
		return filepath.Join(home, ".bashrc"), nil
	case "fish":
		base := os.Getenv("XDG_CONFIG_HOME")
		if base == "" {
			base = filepath.Join(home, ".config")
		}
		return filepath.Join(base, "fish", "functions", "navcd.fish"), nil
	}
	return "", fmt.Errorf("unsupported shell %q (supported: %s)", shellName, strings.Join(Supported, ", "))
}

// Result describes what Install did.
type Result struct {
	ConfigFile string
	Updated    bool // an existing managed block was replaced
	// LegacyLine is the 1-based line of a hand-written navcd() found outside
	// the managed block, or 0.
	LegacyLine int
}

var legacyDef = regexp.MustCompile(`^\s*(function\s+)?navcd\s*(\(\s*\))?\s*\{?\s*$`)

// Install writes (or refreshes) the navcd function in the shell's config.
func Install(shellName, binPath string) (Result, error) {
	snippet, err := Snippet(shellName, binPath)
	if err != nil {
		return Result{}, err
	}
	path, err := ConfigFile(shellName)
	if err != nil {
		return Result{}, err
	}
	res := Result{ConfigFile: path}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return res, err
	}

	if shellName == "fish" {
		// fish autoloads functions/<name>.fish, so the file is ours entirely.
		_, statErr := os.Stat(path)
		res.Updated = statErr == nil
		return res, os.WriteFile(path, []byte(snippet+"\n"), 0644)
	}

	existing, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return res, err
	}
	content := string(existing)
	block := beginMarker + "\n" + snippet + "\n" + endMarker + "\n"

	if stripped, found := removeBlock(content); found {
		content = stripped
		res.Updated = true
	}
	res.LegacyLine = findLegacy(content)

	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	if content != "" {
		content += "\n"
	}
	content += block

	return res, os.WriteFile(path, []byte(content), 0644)
}

// Uninstall removes the managed navcd function. It returns the config file
// touched and whether anything was removed.
func Uninstall(shellName string) (string, bool, error) {
	path, err := ConfigFile(shellName)
	if err != nil {
		return "", false, err
	}
	if shellName == "fish" {
		err := os.Remove(path)
		if os.IsNotExist(err) {
			return path, false, nil
		}
		return path, err == nil, err
	}

	existing, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return path, false, nil
	} else if err != nil {
		return path, false, err
	}
	stripped, found := removeBlock(string(existing))
	if !found {
		return path, false, nil
	}
	return path, true, os.WriteFile(path, []byte(stripped), 0644)
}

// removeBlock strips the managed block (and the blank line before it).
func removeBlock(content string) (string, bool) {
	start := strings.Index(content, beginMarker)
	if start < 0 {
		return content, false
	}
	rel := strings.Index(content[start:], endMarker)
	if rel < 0 {
		return content, false
	}
	end := start + rel + len(endMarker)
	if end < len(content) && content[end] == '\n' {
		end++
	}
	before := strings.TrimRight(content[:start], "\n")
	after := content[end:]
	if before != "" {
		before += "\n"
	}
	if before != "" && after != "" {
		before += "\n"
	}
	return before + after, true
}

func findLegacy(content string) int {
	for i, line := range strings.Split(content, "\n") {
		if legacyDef.MatchString(line) {
			return i + 1
		}
	}
	return 0
}

var safePath = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)

// quote single-quotes s for POSIX shells, or for fish when fish is true.
func quote(s string, fish bool) string {
	if safePath.MatchString(s) {
		return s
	}
	if fish {
		s = strings.ReplaceAll(s, `\`, `\\`)
		return "'" + strings.ReplaceAll(s, "'", `\'`) + "'"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
