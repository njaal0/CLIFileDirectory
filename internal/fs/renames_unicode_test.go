package fs

import (
	"maps"
	"path/filepath"
	"testing"

	"github.com/njaal0/CLIFileDirectory/internal/paths"
)

// Some disks consider names to be the same that paths.Fold doesn't. That has to
// be found before anything is renamed.
func TestSameNamesByOtherFoldings(t *testing.T) {
	for _, pair := range [][2]string{{"ß", "ss"}, {"σ", "ς"}, {"s", "ſ"}, {"fi", "\ufb01"}} {
		probe := t.TempDir()
		write(t, filepath.Join(probe, pair[0]), "")
		if !exists(filepath.Join(probe, pair[1])) {
			continue // two names on this disk
		}
		dir := filled(t, "a", "b")
		if err := CheckRenames(dir, []string{"a", "b"}, pair[:]); err == nil {
			t.Errorf("%+q are one name, but aren't refused", pair)
		}
		waitNames(t, StartRenames(dir, []string{"a", "b"}, pair[:]))
		if got := contents(t, dir); !maps.Equal(got, map[string]string{"a": "a", "b": "b"}) {
			t.Errorf("%+q: only some were renamed: %+q", pair, got)
		}
	}
}

// HFS+ and ExFAT list å as two characters, however it was typed. Run with
// TMPDIR on such a disk.
func TestUndoingRenamesToTypedLetters(t *testing.T) {
	const typed = "bl\u00e5"
	for _, test := range []struct {
		label    string
		files    []string
		from, to []string
	}{
		{"swap", []string{typed, "a"}, []string{typed, "a"}, []string{"a", typed}},
		{"chain", []string{typed, "a"}, []string{typed, "a"}, []string{"c", typed}},
		{"case", []string{"Blå"}, []string{"Bl\u00e5"}, []string{typed}},
	} {
		dir := filled(t, test.files...)
		before := contents(t, dir)
		// Names are given as the disk lists them.
		for i := range test.from {
			for _, name := range names(t, dir) {
				if paths.Compose(name) == paths.Compose(test.from[i]) {
					test.from[i] = name
				}
			}
		}
		moves := madeMoves(waitNames(t, StartRenames(dir, test.from, test.to)))
		for _, r := range waitNames(t, StartRestoreNames(moves)).Results {
			if r.Err != nil {
				t.Errorf("%s: %v", test.label, r.Err)
			}
		}
		if got := contents(t, dir); !maps.Equal(got, before) {
			t.Errorf("%s: undone to %+q", test.label, got)
		}
	}
}
