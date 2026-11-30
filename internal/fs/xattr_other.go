//go:build !darwin && !linux

package fs

func copyXattrs(src, dst string) {}
