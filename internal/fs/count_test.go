package fs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestCountContents(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "d/a", "d/.hidden", "d/node_modules/deep/x", "file")
	os.Mkdir(filepath.Join(root, "empty"), 0755)
	d, file, empty, link := filepath.Join(root, "d"), filepath.Join(root, "file"), filepath.Join(root, "empty"), filepath.Join(root, "link")
	if err := os.Symlink(d, link); err != nil {
		t.Skip("symlinks not supported:", err)
	}
	if err := os.Symlink(root, filepath.Join(d, "loop")); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	for _, c := range []struct {
		paths []string
		limit int
		want  Contents
	}{
		{[]string{d, file}, 100, Contents{Folders: 1, Items: 6}},
		{[]string{d, empty}, 6, Contents{Folders: 2, Items: 6}},
		{[]string{d}, 5, Contents{Folders: 1, Items: 5, More: true}},
		{[]string{empty}, 100, Contents{Folders: 1}},
		{[]string{file, link, filepath.Join(root, "missing")}, 100, Contents{}},
	} {
		if got := CountContents(ctx, c.paths, c.limit); got != c.want {
			t.Errorf("%v: got %+v, want %+v", c.paths, got, c.want)
		}
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if got := CountContents(cancelled, []string{d}, 100); got.Items != 0 || !got.More {
		t.Errorf("cancelled: %+v", got)
	}

	if os.Getuid() > 0 {
		locked := filepath.Join(d, "node_modules")
		os.Chmod(locked, 0)
		defer os.Chmod(locked, 0755)
		if got := CountContents(ctx, []string{d}, 100); got.Items != 4 || !got.More {
			t.Errorf("unreadable folder: %+v", got)
		}
	}
}
