package git

import (
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// newRepo makes a repository with one commit, using none of the user's config.
func newRepo(t *testing.T) string {
	t.Helper()
	if available(context.Background()) != nil {
		t.Skip("git isn't available")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	dir := t.TempDir()
	write(t, dir, "sub/tracked", "a")
	write(t, dir, "same", "a")
	write(t, dir, "blåbær og is", "a")
	gitCmd(t, dir, "init", "-q")
	gitCmd(t, dir, "add", ".")
	gitCmd(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "x")
	return dir
}

func gitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	os.MkdirAll(filepath.Dir(path), 0755)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestRead(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "sub/tracked", "changed")
	write(t, dir, "blåbær og is", "changed")
	write(t, dir, "sub/new/deep/file", "x")
	write(t, dir, "staged", "x")
	gitCmd(t, dir, "add", "staged")
	t.Setenv("GIT_DIR", "/nonexistent") // must be ignored

	for _, c := range []struct {
		dir, name string
		want      State
	}{
		{"", "sub", Modified}, {"", "same", Unchanged}, {"", "staged", Added}, {"", "blåbær og is", Modified},
		{"sub", "tracked", Modified}, {"sub", "new", Untracked}, {"sub", "other", Unchanged},
		{"sub/new", "deep", Untracked}, {"sub/new/deep", "file", Untracked},
	} {
		s, err := Read(context.Background(), filepath.Join(dir, c.dir))
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Of(c.name); got != c.want {
			t.Errorf("%s in %q: got %d, want %d", c.name, c.dir, got, c.want)
		}
	}
}

func TestNotARepository(t *testing.T) {
	if s, err := Read(context.Background(), t.TempDir()); err != nil || s.Any() {
		t.Errorf("%+v, %v", s, err)
	}
}

// Each of these makes a plain `git status` run a program, which the test
// confirms first. Read must not.
func TestRepositoryCannotRunPrograms(t *testing.T) {
	for name, c := range map[string]struct {
		setup   func(t *testing.T, dir, command string)
		refused bool
	}{
		"fsmonitor": {func(t *testing.T, dir, command string) {
			gitCmd(t, dir, "config", "core.fsmonitor", command+"; false")
		}, false},
		"filter": {func(t *testing.T, dir, command string) {
			gitCmd(t, dir, "config", "filter.evil.clean", command+"; cat")
			write(t, dir, ".gitattributes", "* filter=evil")
		}, true},
		"filter in an included file": {func(t *testing.T, dir, command string) {
			write(t, dir, "extra", "[FILTER \"e=vil\"]\n\tprocess = x\n[filter \"evil\"]\n\tclean = \""+command+"; cat\"\n")
			gitCmd(t, dir, "config", "include.path", filepath.Join(dir, "extra"))
			write(t, dir, ".gitattributes", "* filter=evil")
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := newRepo(t)
			proof := filepath.Join(t.TempDir(), "ran")
			c.setup(t, dir, "touch "+proof)

			write(t, dir, "same", "b") // same size, so git has to look inside
			_, err := Read(context.Background(), dir)
			ignored, err2 := Ignored(context.Background(), dir)
			if _, statErr := os.Stat(proof); statErr == nil {
				t.Fatal("the repository ran a program")
			}
			if c.refused != errors.Is(err, errUntrusted) || c.refused != errors.Is(err2, errUntrusted) {
				t.Errorf("refused = %v, err = %v and %v", c.refused, err, err2)
			}
			if c.refused && ignored != nil {
				t.Errorf("ignored = %v", ignored)
			}

			cmd := exec.Command("git", "status")
			cmd.Dir = dir
			cmd.Run()
			if _, err := os.Stat(proof); err != nil {
				t.Error("plain git status didn't run it either, so this proves nothing")
			}
		})
	}
}

func TestUsersOwnFiltersAreTrusted(t *testing.T) {
	dir := newRepo(t)
	gitCmd(t, dir, "config", "--global", "filter.lfs.clean", "cat")
	write(t, dir, "same", "changed")
	if s, err := Read(context.Background(), dir); err != nil || s.Of("same") != Modified {
		t.Errorf("%+v, %v", s, err)
	}
}

func TestPartialClonesAreRefused(t *testing.T) {
	dir := newRepo(t)
	gitCmd(t, dir, "config", "remote.origin.promisor", "true")
	if _, err := Read(context.Background(), dir); !errors.Is(err, errUntrusted) {
		t.Errorf("err = %v", err)
	}
}

func TestParsePriorities(t *testing.T) {
	s := parse([]byte("?? d/new\x00 M d/changed\x00UU d/both\x00A  e/added\x00AA f\x00?? "+"g\nh\x00"), "")
	for name, want := range map[string]State{"d": Conflict, "e": Modified, "f": Conflict, "g\nh": Untracked} {
		if got := s.Of(name); got != want {
			t.Errorf("%q: got %d, want %d", name, got, want)
		}
	}
}

func TestIgnored(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, ".gitignore", "dist/\n*.log\n/out/*\nforced\n")
	for _, name := range []string{
		"dist/deep/a", "sub/dist/b", "sub/c.log", "logs/deep/d.log", "out/e", "out/deep/f",
		"new/keep", "new/blåbær\n\"og\" is.log", "forced", "sub/forced", "part/dist/tracked", "part/dist/deep/g",
	} {
		write(t, dir, name, "x")
	}
	gitCmd(t, dir, "add", "-f", "forced", "part/dist/tracked")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(dir, "sub"), link); err != nil {
		t.Skip("symlinks not supported:", err)
	}
	t.Setenv("GIT_DIR", "/nonexistent") // must be ignored

	for _, c := range []struct {
		dir  string
		want []string
	}{
		{dir, []string{"dist", "logs/deep/d.log", "new/blåbær\n\"og\" is.log", "out/deep", "out/e",
			"part/dist/deep", "sub/c.log", "sub/dist", "sub/forced"}},
		{filepath.Join(dir, "sub"), []string{"c.log", "dist", "forced"}},
		{link, []string{"c.log", "dist", "forced"}},
		// Nothing, since these are ignored themselves.
		{filepath.Join(dir, "dist"), nil},
		{filepath.Join(dir, "dist/deep"), nil},
		{filepath.Join(dir, "part/dist"), nil}, // despite the tracked file
		{filepath.Join(dir, "logs"), nil},      // everything in it is
		{filepath.Join(dir, "out"), nil},
		{t.TempDir(), nil}, // not a repository
	} {
		ignored, err := Ignored(context.Background(), c.dir)
		if err != nil {
			t.Errorf("%s: %v", c.dir, err)
		}
		if got := slices.Sorted(maps.Keys(ignored)); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q", c.dir, got)
		}
	}
}

// A .gitignore can start by ignoring everything and then list exceptions.
func TestIgnoredByDefault(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, ".gitignore", "*\n!*/\n!*.go\n")
	write(t, dir, "cmd/main.go", "x")
	write(t, dir, "cmd/main", "x")
	ignored, err := Ignored(context.Background(), dir)
	if err != nil || !ignored["cmd/main"] || ignored["cmd/main.go"] || ignored["cmd"] || ignored["same"] {
		t.Errorf("%v, %v", ignored, err)
	}
}

func TestIgnoredStopsWithContext(t *testing.T) {
	dir := newRepo(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if ignored, err := Ignored(ctx, dir); err == nil || ignored != nil {
		t.Errorf("%v, %v", ignored, err)
	}
}

// In a worktree and a submodule, .git is a file rather than a folder.
func TestIgnoredInWorktreesAndSubmodules(t *testing.T) {
	sub, dir := newRepo(t), newRepo(t)
	gitCmd(t, dir, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "module")
	write(t, dir, ".gitignore", "*.parent\n")
	tree := filepath.Join(t.TempDir(), "tree")
	gitCmd(t, dir, "worktree", "add", "-q", tree)
	write(t, tree, ".gitignore", "*.tree\n")
	for _, name := range []string{"a.parent", "a.tree", "a.module"} {
		write(t, tree, name, "")
		write(t, dir, "module/"+name, "")
	}
	write(t, dir, "module/.gitignore", "*.module\n")

	for folder, want := range map[string][]string{
		tree:                         {"a.tree"},
		filepath.Join(dir, "module"): {"a.module"}, // only its own rules
	} {
		ignored, err := Ignored(context.Background(), folder)
		if got := slices.Sorted(maps.Keys(ignored)); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: got %q, %v", folder, got, err)
		}
	}
}

// Newer versions of git can have hooks in the config, which core.hooksPath
// doesn't turn off.
func TestConfiguredHooksDoNotRun(t *testing.T) {
	dir := newRepo(t)
	proof := filepath.Join(t.TempDir(), "ran")
	gitCmd(t, dir, "config", "hook.evil.command", "touch "+proof+"; true")
	for _, event := range []string{"post-index-change", "pre-auto-gc", "reference-transaction"} {
		gitCmd(t, dir, "config", "--add", "hook.evil.event", event)
	}
	later := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Join(dir, "same"), later, later) // git would refresh its index

	Read(context.Background(), dir)
	Ignored(context.Background(), dir)
	Ignored(context.Background(), filepath.Join(dir, "sub"))
	if _, err := os.Stat(proof); err == nil {
		t.Fatal("the repository ran a program")
	}
	gitCmd(t, dir, "status")
	if _, err := os.Stat(proof); err != nil {
		t.Skip("this git has no hooks in the config")
	}
}

// A repository can point git at any other folder, whose names must not show up.
func TestRedirectedWorkTree(t *testing.T) {
	dir, other := newRepo(t), t.TempDir()
	write(t, dir, "same", "changed")
	write(t, dir, "a.log", "x")
	write(t, other, ".gitignore", "*.log\n")
	write(t, other, "private.log", "x")
	write(t, other, "private", "x")
	gitCmd(t, dir, "config", "core.worktree", other)

	for _, d := range []string{dir, filepath.Join(dir, "sub")} {
		if s, err := Read(context.Background(), d); err != nil || s.Any() {
			t.Errorf("%s: %+v, %v", d, s, err)
		}
		if ignored, err := Ignored(context.Background(), d); err != nil || len(ignored) != 0 {
			t.Errorf("%s: ignored %v, %v", d, ignored, err)
		}
	}
}

// If the work tree is a folder above ours, git looks at ours too, but only
// what's in it may be reported.
func TestWorkTreeAboveRepository(t *testing.T) {
	top := newRepo(t)
	dir := filepath.Join(top, "repo")
	write(t, top, ".gitignore", "*.log\n")
	write(t, top, "outside", "x")
	write(t, top, "outside.log", "x")
	write(t, top, "sub/outside.log", "x")
	write(t, dir, "sub/tracked", "a")
	write(t, dir, "same", "a")
	gitCmd(t, dir, "init", "-q")
	gitCmd(t, dir, "config", "core.worktree", top)
	gitCmd(t, dir, "add", ".")
	gitCmd(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "x")
	write(t, dir, "sub/tracked", "changed")
	write(t, dir, "new", "x")
	write(t, dir, "sub/in.log", "x")

	for _, c := range []struct {
		dir     string
		items   map[string]State
		ignored []string
	}{
		{dir, map[string]State{"sub": Modified, "new": Untracked}, []string{"sub/in.log"}},
		{filepath.Join(dir, "sub"), map[string]State{"tracked": Modified}, []string{"in.log"}},
	} {
		s, err := Read(context.Background(), c.dir)
		if err != nil || !maps.Equal(s.items, c.items) || s.all != Unchanged {
			t.Errorf("%s: %+v, %v", c.dir, s, err)
		}
		ignored, err := Ignored(context.Background(), c.dir)
		if got := slices.Sorted(maps.Keys(ignored)); err != nil || !slices.Equal(got, c.ignored) {
			t.Errorf("%s: ignored %q, %v", c.dir, got, err)
		}
	}
}

// Submodules set core.worktree as well, to the folder they're in.
func TestSubmodule(t *testing.T) {
	source, dir := newRepo(t), newRepo(t)
	gitCmd(t, dir, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", source, "module")
	module := filepath.Join(dir, "module")
	if out, err := run(context.Background(), module, "config", "--local", "core.worktree"); err != nil || len(out) == 0 {
		t.Fatalf("core.worktree isn't set, so this proves nothing: %v", err)
	}
	write(t, module, "same", "changed")
	write(t, module, ".gitignore", "*.log\n")
	write(t, module, "sub/a.log", "x")

	if s, err := Read(context.Background(), module); err != nil || s.Of("same") != Modified || s.Of("sub") != Unchanged {
		t.Errorf("%+v, %v", s, err)
	}
	if ignored, err := Ignored(context.Background(), module); err != nil || len(ignored) != 1 || !ignored["sub/a.log"] {
		t.Errorf("ignored %v, %v", ignored, err)
	}
}
