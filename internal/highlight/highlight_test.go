package highlight

import (
	"context"
	"strings"
	"testing"
)

func TestLines(t *testing.T) {
	lines := strings.Split("package main\n\n/* two\nlines */\nfunc blåbær() { x := \"hei\" + 42 }", "\n")
	out := Lines(context.Background(), "main.go", lines)
	if out == nil {
		t.Fatal("not highlighted")
	}
	kinds := map[string]Kind{}
	for _, line := range out {
		for _, s := range line {
			kinds[strings.TrimSpace(s.Text)] = s.Kind
		}
	}
	for text, want := range map[string]Kind{
		"package": Keyword, "/* two": Comment, "lines */": Comment,
		"blåbær": Name, `"hei"`: String, "42": Number,
	} {
		if kinds[text] != want {
			t.Errorf("%q is %d, want %d", text, kinds[text], want)
		}
	}
}

func TestTextIsNeverChanged(t *testing.T) {
	for _, name := range []string{"a.go", "a.py", "a.md", "a.json", "a.yaml", "a.sh", "a.html", "a.ts", "Makefile", "a.rb"} {
		for _, text := range []string{"", "\n", "x", "x\n", "\n\n  x  \n\n", "'\"`{[(<!--", "a\u2028b"} {
			lines := strings.Split(text, "\n")
			for i, spans := range Lines(context.Background(), name, lines) {
				got := ""
				for _, s := range spans {
					got += s.Text
				}
				if got != lines[i] {
					t.Errorf("%s %q line %d: got %q", name, text, i, got)
				}
			}
		}
	}
}

func TestUnknownOrCancelled(t *testing.T) {
	if Lines(context.Background(), "file.unknown-type", []string{"x"}) != nil {
		t.Error("unknown language was highlighted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if Lines(ctx, "a.go", []string{"package main"}) != nil {
		t.Error("cancelled, but still highlighted")
	}
}
