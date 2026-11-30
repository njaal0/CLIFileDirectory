package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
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
			if _, statErr := os.Stat(proof); statErr == nil {
				t.Fatal("the repository ran a program")
			}
			if c.refused != errors.Is(err, errUntrusted) {
				t.Errorf("refused = %v, err = %v", c.refused, err)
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
