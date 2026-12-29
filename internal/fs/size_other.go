//go:build !unix

package fs

import "os"

type fileID struct{}

// idOf would need every file to be opened on Windows.
func idOf(os.FileInfo) (id fileID, links uint64, ok bool) { return fileID{}, 0, false }

// leastSpace isn't needed where the free space is unknown.
func leastSpace(os.FileInfo) int64 { return 0 }
