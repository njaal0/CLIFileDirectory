//go:build unix

package fs

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestReadPreviewDoesNotBlockOnPipes(t *testing.T) {
	dir := t.TempDir()
	pipe, link := filepath.Join(dir, "pipe"), filepath.Join(dir, "link")
	if err := syscall.Mkfifo(pipe, 0644); err != nil {
		t.Skip("named pipes not supported:", err)
	}
	if err := os.Symlink(pipe, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{pipe, link} {
		done := make(chan error, 1)
		go func() {
			_, _, err := ReadPreview(path, 10)
			done <- err
		}()
		select {
		case err := <-done:
			if !errors.Is(err, ErrNotRegular) {
				t.Errorf("%s: got %v, want ErrNotRegular", filepath.Base(path), err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: ReadPreview blocked", filepath.Base(path))
		}
	}
}

func TestCopyRefusesPipes(t *testing.T) {
	src, dst := dirs(t)
	tree(t, src, "d/file")
	if err := syscall.Mkfifo(filepath.Join(src, "d", "pipe"), 0644); err != nil {
		t.Skip("named pipes not supported:", err)
	}
	s := runTransfer(t, []string{filepath.Join(src, "d")}, dst, false)
	if s.Results[0].Err == nil || len(names(t, dst)) != 0 {
		t.Errorf("err %v, destination holds %v", s.Results[0].Err, names(t, dst))
	}
}
