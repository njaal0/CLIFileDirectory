package fs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Moved records that something was moved or renamed, so that StartRestore can
// put it back. The zero value means there's nothing to put back.
type Moved struct {
	From, To string

	info      os.FileInfo // to recognize it later, together with id
	id        string      // see identity
	trashInfo string      // file describing it in the Trash, if there is one
}

// OK reports whether there's something to put back.
func (m Moved) OK() bool { return m.info != nil }

// RecordMove records that from is now at to.
func RecordMove(from, to string) Moved {
	info, err := os.Lstat(to)
	if err != nil {
		return Moved{}
	}
	return Moved{From: from, To: to, info: info, id: identity(to)}
}

// Matches reports whether what was moved is still there.
func (m Moved) Matches() bool {
	info, err := os.Lstat(m.To)
	return err == nil && m.OK() && m.isSame(info)
}

// isSame reports whether info, which is what's at m.To now, is what was moved.
func (m Moved) isSame(info os.FileInfo) bool {
	return os.SameFile(m.info, info) &&
		m.info.Mode().Type() == info.Mode().Type() &&
		m.id == identity(m.To)
}

// Updated returns m for what's there now. It's for files the user has just
// edited, as many editors save by replacing the file with a new one.
func (m Moved) Updated() Moved {
	if info, err := os.Lstat(m.To); err == nil {
		m.info, m.id = info, identity(m.To)
	}
	return m
}

// StartRestore moves items back in the background. Each one goes back to
// exactly where it was, or stays where it is if that place is taken. It's also
// left alone if something else has taken its place in the meantime.
func StartRestore(moves []Moved) *Transfer {
	items := make([]transferItem, len(moves))
	for i, m := range moves {
		items[i] = transferItem{
			src: m.To, dir: filepath.Dir(m.From), name: filepath.Base(m.From), restore: &m,
		}
	}
	t := &Transfer{}
	go t.run(items, true)
	return t
}

// checkRestore checks that info, which is what's there now, is what was moved.
func (m Moved) checkRestore(info os.FileInfo) error {
	if !m.isSame(info) {
		return errors.New("something else has taken its place")
	}
	if _, err := os.Stat(filepath.Dir(m.From)); err != nil {
		return fmt.Errorf("can't open its original folder: %w", err)
	}
	return nil
}

// isFree reports whether nothing is at path. Not being able to tell is an
// error, since a rename would replace whatever is there.
func isFree(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	return false, err
}
