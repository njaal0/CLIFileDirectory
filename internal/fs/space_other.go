//go:build !darwin && !linux

package fs

func diskFree(string) (free int64, ok bool) { return 0, false }
