package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStablePath(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	exe := filepath.Join(root, "Cellar", "navcd", "1.0.0", "bin", "filenav")
	other := filepath.Join(root, "other")
	os.MkdirAll(bin, 0755)
	os.MkdirAll(filepath.Dir(exe), 0755)
	os.WriteFile(exe, []byte("x"), 0755)
	os.WriteFile(other, []byte("x"), 0755)
	link := filepath.Join(bin, "filenav")
	if err := os.Symlink(exe, link); err != nil {
		t.Skip("symlinks not supported:", err)
	}

	t.Setenv("PATH", bin)
	if got := stablePath(exe); got != link {
		t.Errorf("got %s, want the link on PATH", got)
	}
	if got := stablePath(other); got != other {
		t.Errorf("a different filenav on PATH was used: %s", got)
	}
	t.Setenv("PATH", "")
	if got := stablePath(exe); got != exe {
		t.Errorf("not on PATH: got %s", got)
	}
}
