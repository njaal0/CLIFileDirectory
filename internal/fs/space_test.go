package fs

import (
	"path/filepath"
	"testing"
)

func TestDiskFree(t *testing.T) {
	dir := t.TempDir()
	free, ok := diskFree(dir)
	if free < 0 || !ok && free != 0 { // it's unknown on many disks
		t.Errorf("got %d, %v", free, ok)
	}
	if free, ok := diskFree(filepath.Join(dir, "missing")); ok {
		t.Errorf("a missing folder has %d free", free)
	}
}

func TestFormatSize(t *testing.T) {
	for n, want := range map[int64]string{
		0: "0 B", 1023: "1023 B", 1024: "1.0 KB", 1536: "1.5 KB", 42 << 30 / 10: "4.2 GB", 1<<63 - 1: "8.0 EB",
	} {
		if got := FormatSize(n); got != want {
			t.Errorf("%d: got %q, want %q", n, got, want)
		}
	}
}
