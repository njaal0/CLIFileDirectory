//go:build unix

package fs

import (
	"path/filepath"
	"slices"
	"syscall"
	"testing"
)

func TestSearchDoesNotBlockOnPipes(t *testing.T) {
	root := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(root, "a"), 0644); err != nil {
		t.Skip("named pipes not supported:", err)
	}
	write(t, filepath.Join(root, "b"), "hit")
	matches, status := search(t, root, "hit")
	if !slices.Equal(where(matches), []string{"b:1"}) || status != (SearchStatus{Done: true, Files: 1}) {
		t.Errorf("%v %+v", where(matches), status)
	}
}
