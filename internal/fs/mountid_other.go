//go:build unix && !linux

package fs

// mountID is only used on Linux, and in tests.
func mountID(path string) (string, error) { return deviceID(path) }
