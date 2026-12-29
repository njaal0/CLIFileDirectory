// Package git reports which files have changed or are ignored, without trusting the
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
	dir, prefix, ok, err := locate(ctx, dir)
	if !ok {
		return Status{}, err
	}
	out, err := run(ctx, dir, "status", "--porcelain=v1", "-z", "--no-renames",
		"--untracked-files=normal",
		"--ignore-submodules=all", // submodules have configs of their own
		"--", ".")
	if err != nil {
		return Status{}, err
	}
	return parse(out, prefix), nil
}

// Ignored returns the files and folders below dir that git ignores, relative
// to dir. A folder that's ignored as a whole is listed instead of its contents.
// It's empty if dir isn't in a repository, or is ignored itself: someone
// looking there wants to see what's in it.
func Ignored(ctx context.Context, dir string) (map[string]bool, error) {
	dir, _, ok, err := locate(ctx, dir)
	if !ok {
		return nil, err
	}
	// The top of a repository can't be ignored, but git says it is if
	// .gitignore starts with "*".
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
		// Without --no-index, a folder with tracked files never counts.
		_, err := run(ctx, dir, "check-ignore", "--quiet", "--no-index", ".")
		if err == nil {
			return nil, nil
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 { // 1 means no
			return nil, err
		}
	}
	out, err := run(ctx, dir, "ls-files", "--others", "--ignored", "--exclude-standard", "--directory", "-z")
	if err != nil {
		return nil, err
	}
	return parseIgnored(out), nil
}

// locate returns the real path of dir, and the path to it from the top of its
// work tree. If ok is false, git must not be asked about dir.
func locate(ctx context.Context, dir string) (realDir, prefix string, ok bool, err error) {
	// Commands like "cd link/.." can make the path and the real location
	// differ. Git uses the real one.
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil || !inRepo(dir) {
		return "", "", false, err
	}
	if err := available(ctx); err != nil {
		return "", "", false, err
	}
	if err := checkConfig(ctx, dir); err != nil {
		return "", "", false, err
	}
	out, err := run(ctx, dir, "rev-parse", "--is-inside-work-tree", "--show-prefix")
	if err != nil {
		return "", "", false, err
	}
	// With core.worktree, a repository can make git read some other folder
	// instead of ours. Submodules use it too, but for the folder they're in.
	prefix, ok = strings.CutPrefix(string(out), "true\n")
	return dir, strings.TrimSuffix(prefix, "\n"), ok, nil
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

// parseIgnored reads `git ls-files --others --ignored --directory -z`.
func parseIgnored(out []byte) map[string]bool {
	ignored := map[string]bool{}
	entries := strings.Split(string(out), "\x00")
	for _, entry := range entries {
		path := strings.TrimSuffix(entry, "/")
		if path == "." {
			return nil // everything in our folder is ignored, so treat it as ignored too
		}
		if path != "" {
			ignored[filepath.FromSlash(path)] = true
		}
	}
	// Git also lists folders that aren't ignored but only have ignored files,
	// and then lists the files as well.
	for _, entry := range entries {
		delete(ignored, filepath.Dir(filepath.FromSlash(strings.TrimSuffix(entry, "/"))))
	}
	return ignored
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
