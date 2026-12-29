//go:build !darwin

package fs

import "os"

func onlineOnly(os.FileInfo) bool { return false }
