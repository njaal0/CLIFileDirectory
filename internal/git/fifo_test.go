//go:build unix

package git

import (
	"context"
	"errors"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Git waits forever for someone to write to the pipe.
func TestStopsWithContextWhenGitignoreIsAPipe(t *testing.T) {
	dir := newRepo(t)
	if err := syscall.Mkfifo(filepath.Join(dir, ".gitignore"), 0644); err != nil {
		t.Skip("named pipes not supported:", err)
	}
	for name, read := range map[string]func(context.Context) error{
		"Read":    func(ctx context.Context) error { _, err := Read(ctx, dir); return err },
		"Ignored": func(ctx context.Context) error { _, err := Ignored(ctx, dir); return err },
	} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- read(ctx) }()
		select {
		case err := <-done:
			if err == nil || !errors.Is(ctx.Err(), context.DeadlineExceeded) {
				t.Errorf("%s: %v, so it never waited for the pipe", name, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s is still running", name)
		}
	}
}
