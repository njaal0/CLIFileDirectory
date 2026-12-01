//go:build darwin || linux

package fs

import (
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestKeepXattr(t *testing.T) {
	for _, c := range []struct {
		goos, name string
		want       bool
	}{
		{"linux", "user.comment", true},
		{"linux", "security.selinux", false},
		{"linux", "security.capability", false},
		{"linux", "system.posix_acl_access", false},
		{"linux", "trusted.x", false},
		{"darwin", "com.apple.metadata:_kMDItemUserTags", true},
	} {
		if got := keepXattr(c.goos, c.name); got != c.want {
			t.Errorf("%s on %s: got %v", c.name, c.goos, got)
		}
	}
}

func TestCopyKeepsUserXattrs(t *testing.T) {
	src, dst := dirs(t)
	path := filepath.Join(src, "a")
	write(t, path, "x")
	if err := unix.Lsetxattr(path, "user.navcd", []byte("value"), 0); err != nil {
		t.Skip("extended attributes not supported:", err)
	}
	runTransfer(t, []string{path}, dst, false)
	buf := make([]byte, 20)
	n, err := unix.Lgetxattr(filepath.Join(dst, "a"), "user.navcd", buf)
	if err != nil || string(buf[:n]) != "value" {
		t.Errorf("got %q, %v", buf[:max(n, 0)], err)
	}
}
