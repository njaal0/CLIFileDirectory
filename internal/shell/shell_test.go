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
	original := "export FOO=1\n\nnavcd() {\n  cd \"$(command old)\"\n}\n"
	if err := os.WriteFile(rc, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}

	res, err := Install("zsh", "/usr/local/bin/navcd")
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
	res, err = Install("zsh", "/opt/my bin/navcd")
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
	if !strings.Contains(string(got), `command '/opt/my bin/navcd' "$@"`) {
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
	if _, err := Install("zsh", "/bin/navcd"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(home, ".zshrc"))
	if !strings.HasPrefix(string(got), beginMarker) {
		t.Errorf("unexpected content:\n%s", got)
	}
}

func TestUnsupportedShell(t *testing.T) {
	if _, err := Install("tcsh", "/bin/navcd"); err == nil {
		t.Error("expected error for unsupported shell")
	}
}

func TestQuote(t *testing.T) {
	cases := map[string]string{
		"/usr/bin/navcd": "/usr/bin/navcd",
		"/a b/navcd":     "'/a b/navcd'",
		"/it's/navcd":    `'/it'\''s/navcd'`,
	}
	for in, want := range cases {
		if got := quote(in, false); got != want {
			t.Errorf("quote(%q) = %s, want %s", in, got, want)
		}
	}
	if got := quote("/it's/navcd", true); got != `'/it\'s/navcd'` {
		t.Errorf("fish quote = %s", got)
	}
}

func TestReplacesBlockFromFilenav(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")
	rc := filepath.Join(home, ".zshrc")
	os.WriteFile(rc, []byte("a=1\n\n"+beginMarkers[1]+"\nnavcd() {\n  old filenav\n}\n"+endMarker+"\n\nb=2\n"), 0644)

	if ok, err := Installed("zsh", "/bin/navcd"); ok || err != nil {
		t.Errorf("before: %v, %v", ok, err)
	}
	if res, err := Install("zsh", "/bin/navcd"); err != nil || !res.Updated {
		t.Fatalf("%+v, %v", res, err)
	}
	if ok, err := Installed("zsh", "/bin/navcd"); !ok || err != nil {
		t.Errorf("after: %v, %v", ok, err)
	}
	if ok, _ := Installed("zsh", "/other/navcd"); ok {
		t.Error("a function for another program counts as installed")
	}
	got, _ := os.ReadFile(rc)
	if s := string(got); strings.Contains(s, "filenav") || !strings.HasPrefix(s, "a=1\n\nb=2\n") {
		t.Errorf("got:\n%s", s)
	}
}

func TestMissingEndMarkerKeepsUsersContent(t *testing.T) {
	content := beginMarker + "\nold\n# the end marker was deleted\nmine=1\n\n" +
		beginMarker + "\nnew\n" + endMarker + "\nalso_mine=2\n" + endMarker + "\n"
	got, found := removeBlock(content)
	if !found || !strings.Contains(got, "mine=1") || !strings.Contains(got, "also_mine=2") || strings.Contains(got, "new") {
		t.Errorf("found %v, got:\n%s", found, got)
	}
}

func TestFishKeepsUsersOwnFunction(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	path := filepath.Join(config, "fish", "functions", "navcd.fish")

	if _, err := Install("fish", "/bin/navcd"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := Installed("fish", "/bin/navcd"); !ok {
		t.Error("not installed")
	}
	if _, removed, err := Uninstall("fish"); !removed || err != nil {
		t.Errorf("uninstall: %v, %v", removed, err)
	}

	for content, ours := range map[string]bool{
		"function navcd\n    cd ~/mine\nend\n":                                  false,
		"function navcd\n    set -l dir (command /go/bin/filenav $argv)\nend\n": true,
	} {
		os.WriteFile(path, []byte(content), 0644)
		if !ours {
			if _, removed, _ := Uninstall("fish"); removed {
				t.Error("removed the user's own function")
			}
		}
		_, err := Install("fish", "/bin/navcd")
		got, _ := os.ReadFile(path)
		if replaced := string(got) != content; replaced != ours || (err == nil) != ours {
			t.Errorf("%q: replaced %v, err %v", content, replaced, err)
		}
	}
}
