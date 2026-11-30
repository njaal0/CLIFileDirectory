package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStablePath(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	exe := filepath.Join(root, "Cellar", "navcd", "1.0.0", "bin", "navcd")
	other := filepath.Join(root, "other")
	os.MkdirAll(bin, 0755)
	os.MkdirAll(filepath.Dir(exe), 0755)
	os.WriteFile(exe, []byte("x"), 0755)
	os.WriteFile(other, []byte("x"), 0755)
	link := filepath.Join(bin, "navcd")
	if err := os.Symlink(exe, link); err != nil {
		t.Skip("symlinks not supported:", err)
	}

	t.Setenv("PATH", bin)
	if got := stablePath(exe); got != link {
		t.Errorf("got %s, want the link on PATH", got)
	}
	if got := stablePath(other); got != other {
		t.Errorf("a different navcd on PATH was used: %s", got)
	}
	t.Setenv("PATH", "")
	if got := stablePath(exe); got != exe {
		t.Errorf("not on PATH: got %s", got)
	}
}

func TestConfirm(t *testing.T) {
	for input, want := range map[string]bool{"\n": true, "Y\n": true, "yes\r\n": true, "n\n": false, "what\nNO\n": false} {
		in := strings.NewReader(input + "rest")
		got, err := confirm(in, io.Discard, "")
		if err != nil || got != want {
			t.Errorf("%q: got %v, %v", input, got, err)
		}
		if rest, _ := io.ReadAll(in); string(rest) != "rest" {
			t.Errorf("%q: left %q for the app", input, rest)
		}
	}
	if _, err := confirm(strings.NewReader("y"), io.Discard, ""); err == nil {
		t.Error("an unfinished answer isn't an answer")
	}
}
