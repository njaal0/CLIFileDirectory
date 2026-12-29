//go:build !unix

package fs

// trashOnDisk needs Unix file owners.
func trashOnDisk(string, int) (Moved, error) { return Moved{}, errOtherDisk }

func onOtherDisk(string, string) bool { return false }
