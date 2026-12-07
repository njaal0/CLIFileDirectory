package paths

import (
	"path/filepath"
	"testing"
)

func TestTildify(t *testing.T) {
	home := filepath.FromSlash("/Users/me")
	for in, want := range map[string]string{
		"/Users/me":           "~",
		"/Users/me/a b":       "~/a b",
		"/Users/me-work/x":    "/Users/me-work/x",
		"/Users/meg":          "/Users/meg",
		"/tmp":                "/tmp",
		"relative/Users/me/x": "relative/Users/me/x",
	} {
		if got := tildify(filepath.FromSlash(in), home); got != filepath.FromSlash(want) {
			t.Errorf("tildify(%q) = %q, want %q", in, got, want)
		}
	}
	if got := tildify("/Users/me", ""); got != "/Users/me" {
		t.Errorf("without a home folder: %q", got)
	}
}

func TestExpandHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // on Windows
	for in, want := range map[string]string{
		"~":      home,
		"~/a":    filepath.Join(home, "a"),
		"~other": "~other",
		"a/~":    "a/~",
	} {
		if got := ExpandHome(in); got != want {
			t.Errorf("ExpandHome(%q) = %q, want %q", in, got, want)
		}
		if in == "~" || in == "~/a" {
			if back := Tildify(ExpandHome(in)); back != filepath.FromSlash(in) {
				t.Errorf("round trip of %q gave %q", in, back)
			}
		}
	}
}
