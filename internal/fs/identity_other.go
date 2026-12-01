//go:build !linux

package fs

// identity is only needed on Linux. APFS, for one, doesn't reuse inode numbers.
func identity(string) string { return "" }
