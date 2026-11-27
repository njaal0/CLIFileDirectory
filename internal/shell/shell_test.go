package shell

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallIsIdempotentAndUninstallRestores(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")

	rc := filepath.Join(home, ".zshrc")
	original := "export FOO=1\n\nnavcd() {\n  cd \"$(command filenav)\"\n}\n"
	if err := os.WriteFile(rc, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}

	res, err := Install("zsh", "/usr/local/bin/filenav")
	if err != nil {
		t.Fatal(err)
	}
	if res.Updated {
		t.Error("first install reported Updated")
	}
	if res.LegacyLine != 3 {
		t.Errorf("LegacyLine = %d, want 3", res.LegacyLine)
	}

	// Second install with a new path replaces the block rather than appending.
	res, err = Install("zsh", "/opt/my bin/filenav")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Updated {
		t.Error("second install did not report Updated")
	}
	got, _ := os.ReadFile(rc)
	if n := strings.Count(string(got), beginMarker); n != 1 {
		t.Fatalf("found %d managed blocks, want 1:\n%s", n, got)
	}
	if !strings.Contains(string(got), `command '/opt/my bin/filenav' "$@"`) {
		t.Errorf("block does not reference the new, quoted path:\n%s", got)
	}
	if !strings.HasPrefix(string(got), original) {
		t.Errorf("existing config was modified:\n%s", got)
	}

	path, removed, err := Uninstall("zsh")
	if err != nil || !removed || path != rc {
		t.Fatalf("Uninstall = %q, %v, %v", path, removed, err)
	}
	got, _ = os.ReadFile(rc)
	if string(got) != original {
		t.Errorf("after uninstall got:\n%q\nwant:\n%q", got, original)
	}
}

func TestInstallCreatesMissingConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")
	if _, err := Install("zsh", "/bin/filenav"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(home, ".zshrc"))
	if !strings.HasPrefix(string(got), beginMarker) {
		t.Errorf("unexpected content:\n%s", got)
	}
}

func TestUnsupportedShell(t *testing.T) {
	if _, err := Install("tcsh", "/bin/filenav"); err == nil {
		t.Error("expected error for unsupported shell")
	}
}

func TestQuote(t *testing.T) {
	cases := map[string]string{
		"/usr/bin/filenav": "/usr/bin/filenav",
		"/a b/filenav":     "'/a b/filenav'",
		"/it's/filenav":    `'/it'\''s/filenav'`,
	}
	for in, want := range cases {
		if got := quote(in, false); got != want {
			t.Errorf("quote(%q) = %s, want %s", in, got, want)
		}
	}
	if got := quote("/it's/filenav", true); got != `'/it\'s/filenav'` {
		t.Errorf("fish quote = %s", got)
	}
}
