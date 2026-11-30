// Package git reports which files have changed, without trusting the
// repository it looks at.
//
// A repository's own config can name programs for git to run, and even
// `git status` runs some of them. Since simply browsing to a folder triggers
// this package, it must never run anything a repository asks for.
package git

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// State says how an item differs from the last commit. Higher values take
// priority when a folder contains several kinds of changes.
type State int

const (
	Unchanged State = iota
	Untracked
	Added
	Modified
	Conflict
)

// Status holds the states of the items directly inside one folder.
type Status struct {
	items map[string]State
	all   State // applies to every item, for folders that are new themselves
}

// Of returns the state of the item called name.
func (s Status) Of(name string) State { return max(s.items[name], s.all) }

// Any reports whether anything is marked.
func (s Status) Any() bool { return len(s.items) > 0 || s.all != Unchanged }

var errUntrusted = errors.New("the repository defines its own commands")

// Read returns the status of the items in dir. It's empty if dir isn't in a
// repository.
func Read(ctx context.Context, dir string) (Status, error) {
	// Commands like "cd link/.." can make the path and the real location
	// differ. Git uses the real one.
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil || !inRepo(dir) {
		return Status{}, err
	}
	if err := available(ctx); err != nil {
		return Status{}, err
	}
	if err := checkConfig(ctx, dir); err != nil {
		return Status{}, err
	}
	prefix, err := run(ctx, dir, "rev-parse", "--show-prefix")
	if err != nil {
		return Status{}, err
	}
	out, err := run(ctx, dir, "status", "--porcelain=v1", "-z", "--no-renames",
		"--untracked-files=normal",
		"--ignore-submodules=all", // submodules have configs of their own
		"--", ".")
	if err != nil {
		return Status{}, err
	}
	return parse(out, strings.TrimSuffix(string(prefix), "\n")), nil
}

// inRepo saves starting git for every folder that isn't in a repository.
func inRepo(dir string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// available checks that git can be run. Without Apple's developer tools,
// macOS has a placeholder git that opens an install window instead.
func available(ctx context.Context) error {
	path, err := exec.LookPath("git")
	if err != nil {
		return err
	}
	if runtime.GOOS == "darwin" && path == "/usr/bin/git" {
		return exec.CommandContext(ctx, "/usr/bin/xcode-select", "-p").Run()
	}
	return nil
}

// checkConfig refuses repositories whose own config could make git status run
// a program in a way that options can't prevent. Reading the config doesn't
// run anything. The user's own config is trusted, so a normal Git LFS
// installation works.
func checkConfig(ctx context.Context, dir string) error {
	out, err := run(ctx, dir, "config", "--list", "--show-scope", "--name-only", "-z")
	if err != nil {
		return err
	}
	fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if len(fields)%2 != 0 {
		return errors.New("unexpected output from git config")
	}
	for i := 0; i < len(fields); i += 2 {
		scope, key := fields[i], strings.ToLower(fields[i+1])
		switch scope {
		case "system", "global", "command":
			continue
		}
		if strings.HasPrefix(key, "filter.") || // run on file contents
			key == "extensions.partialclone" || // these can trigger a download
			strings.HasSuffix(key, ".promisor") ||
			strings.HasSuffix(key, ".partialclonefilter") {
			return errUntrusted
		}
	}
	return nil
}

func run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{
		"--no-optional-locks", // don't write to the repository
		"-c", "core.fsmonitor=false",
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "safe.bareRepository=explicit",
	}, args...)...)
	cmd.Dir = dir
	for _, v := range os.Environ() {
		// Variables like GIT_DIR would point git at some other repository.
		if !strings.HasPrefix(v, "GIT_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env,
		"GIT_ALLOW_PROTOCOL=none", // never connect to anything
		"GIT_NO_LAZY_FETCH=1",
		"GIT_TERMINAL_PROMPT=0",
	)
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

// parse reads `git status --porcelain=v1 -z`. Its paths start at the top of
// the repository, and prefix is the path from there to our folder.
func parse(out []byte, prefix string) Status {
	s := Status{items: map[string]State{}}
	for _, entry := range bytes.Split(out, []byte{0}) {
		if len(entry) < 4 {
			continue
		}
		code, path := string(entry[:2]), string(entry[3:])
		state := stateOf(code)

		rel, ok := strings.CutPrefix(path, prefix)
		if !ok || rel == "" {
			// A folder that's new as a whole is listed instead of its contents.
			if strings.HasSuffix(path, "/") && strings.HasPrefix(prefix, path) {
				s.all = max(s.all, state)
			}
			continue
		}
		name, inside, _ := strings.Cut(rel, "/")
		if inside != "" && state == Added {
			state = Modified // the folder has something new, but isn't new itself
		}
		s.items[name] = max(s.items[name], state)
	}
	return s
}

func stateOf(code string) State {
	switch {
	case code == "??":
		return Untracked
	case strings.Contains(code, "U") || code == "AA" || code == "DD":
		return Conflict
	case code[0] == 'A':
		return Added
	}
	return Modified
}
