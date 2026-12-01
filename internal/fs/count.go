package fs

import (
	"context"
	"os"
	"path/filepath"
)

// Contents says how much is inside some folders, at any depth.
type Contents struct {
	Folders int  // how many of the given paths are folders
	Items   int  // everything inside them, including hidden files
	More    bool // there may be more: the limit was reached or a folder couldn't be read
}

// CountContents counts what's inside those of paths that are folders. It stops
// at limit, or when ctx is cancelled. Symlinks aren't followed, since deleting
// one doesn't affect what it points to.
func CountContents(ctx context.Context, paths []string, limit int) Contents {
	var c Contents
	var queue []string
	for _, path := range paths {
		if info, err := os.Lstat(path); err == nil && info.IsDir() {
			c.Folders++
			queue = append(queue, path)
		}
	}
	for len(queue) > 0 {
		dir := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if ctx.Err() != nil {
			c.More = true
			return c
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			c.More = true
		}
		for _, e := range entries { // may be partly filled despite an error
			if c.Items == limit {
				c.More = true
				return c
			}
			c.Items++
			if e.IsDir() {
				queue = append(queue, filepath.Join(dir, e.Name()))
			}
		}
	}
	return c
}
