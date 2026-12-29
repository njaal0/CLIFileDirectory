package fs

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/njaal0/CLIFileDirectory/internal/paths"
)

func waitNames(t *testing.T, r *Renames) TransferStatus {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if s := r.Status(); s.Done {
			return s
		}
	}
	t.Fatal("renaming didn't finish")
	return TransferStatus{}
}

// contents returns what's in each file in dir. The tests write a file's
// original name in it, to follow where it goes.
func contents(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, name := range names(t, dir) {
		out[name] = read(t, filepath.Join(dir, name))
	}
	return out
}

func filled(t *testing.T, files ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range files {
		write(t, filepath.Join(dir, name), name)
	}
	return dir
}

// pairs splits "a>b b>a" into old and new names.
func pairs(s string) (from, to []string) {
	for _, pair := range strings.Fields(s) {
		a, b, _ := strings.Cut(pair, ">")
		from, to = append(from, a), append(to, b)
	}
	return from, to
}

// hookRenames calls before ahead of each rename, counted from 1. The rename
// fails if that returns an error.
func hookRenames(t *testing.T, before func(n int, from, to string) error) (stop func()) {
	old, n := renameExclusive, 0
	renameExclusive = func(from, to string) error {
		n++
		if err := before(n, from, to); err != nil {
			return err
		}
		return old(from, to)
	}
	stop = func() { renameExclusive = old }
	t.Cleanup(stop)
	return stop
}

func madeMoves(s TransferStatus) (moves []Moved) {
	for _, r := range s.Results {
		if r.Moved.OK() {
			moves = append(moves, r.Moved)
		}
	}
	return moves
}

func swapCase(s string) string {
	return strings.Map(func(r rune) rune {
		if 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' {
			return r ^ 0x20
		}
		return r
	}, s)
}

var renameCases = []string{
	"a>x",
	"a>b b>a",         // swap
	"a>b b>c",         // chain
	"b>c a>b",         // the same, in the other order
	"a>b b>c c>a",     // cycle
	"c>a a>b b>c d>e", // and something else
	"a>b b>a c>d d>c", // two swaps
	"a>A",             // change of case only
	"a>B b>c",         // and one that waits for another item
	"a>B b>A",
	"a>b b>c c>d d>x",
}

func TestRenamesAndTheirUndo(t *testing.T) {
	for _, test := range renameCases {
		from, to := pairs(test)
		dir := filled(t, "a", "b", "c", "d", "other")
		// The items not mentioned are in the way of some of the new names.
		for _, name := range []string{"a", "b", "c", "d"} {
			if !slices.Contains(from, name) {
				os.Remove(filepath.Join(dir, name))
			}
		}
		before := contents(t, dir)
		want := map[string]string{"other": "other"}
		for i := range from {
			want[to[i]] = from[i]
		}

		if err := CheckRenames(dir, from, to); err != nil {
			t.Errorf("%s: %v", test, err)
		}
		s := waitNames(t, StartRenames(dir, from, to))
		if got := contents(t, dir); !maps.Equal(got, want) || len(s.Results) != len(from) {
			t.Errorf("%s: got %v, results %+v", test, got, s.Results)
		}
		moves := madeMoves(s)
		s = waitNames(t, StartRestoreNames(moves))
		if got := contents(t, dir); !maps.Equal(got, before) || len(s.Results) != len(from) {
			t.Errorf("%s: undone to %v, results %+v", test, got, s.Results)
		}
	}
}

func TestRenameProblemsAreFoundFirst(t *testing.T) {
	for _, test := range []struct{ renames, want string }{
		{"a>x b>x", `b: "x" is used twice`},
		{"a>x b>c", `b: "c" already exists`},
		{"a>b", `a: "b" already exists`},
		{"a>x b>", "b: name cannot be empty"},
		{"a>x b>..", "b: invalid name"},
		{"a>x b>c/d", "b: name cannot contain /"},
		{"a>x b>c\x1bd", "b: name cannot contain line breaks"},
		{"a>x gone>y", "gone: "},
		{"a>" + strings.Repeat("x", 300), "a: "},
	} {
		dir := filled(t, "a", "b", "c")
		before := contents(t, dir)
		from, to := pairs(test.renames)
		err := CheckRenames(dir, from, to)
		if err == nil || !strings.HasPrefix(err.Error(), test.want) {
			t.Errorf("%q: %v", test.renames, err)
		}
		s := waitNames(t, StartRenames(dir, from, to))
		if len(s.Results) != 1 || s.Results[0].Err == nil || !maps.Equal(contents(t, dir), before) {
			t.Errorf("%q: something was renamed: %+v", test.renames, s.Results)
		}
	}
}

func TestSimilarNewNames(t *testing.T) {
	for _, pair := range [][2]string{{"new", "NEW"}, {"bl\u00e5", "bla\u030a"}} {
		dir := filled(t, "a", "b", "caf\u00e9")
		probe := t.TempDir()
		write(t, filepath.Join(probe, pair[0]), "")
		same := exists(filepath.Join(probe, pair[1]))
		err := CheckRenames(dir, []string{"a", "b"}, pair[:])
		if same != (err != nil) {
			t.Errorf("%q: same name on disk: %v, but got %v", pair, same, err)
		}
		if same && !strings.Contains(err.Error(), "same name on this disk") {
			t.Error(err)
		}

		// One that's there already.
		write(t, filepath.Join(dir, pair[0]), "")
		if err := CheckRenames(dir, []string{"a"}, pair[1:]); same != (err != nil) {
			t.Errorf("%q: same name on disk: %v, but got %v", pair, same, err)
		}
	}
}

func TestHardLinksAreSeparateNames(t *testing.T) {
	dir := filled(t, "a")
	if err := os.Link(filepath.Join(dir, "a"), filepath.Join(dir, "b")); err != nil {
		t.Skip("hard links not supported:", err)
	}
	if err := CheckRenames(dir, []string{"a"}, []string{"b"}); err == nil {
		t.Error("b is another entry")
	}
	if s := waitNames(t, StartRenames(dir, []string{"a", "b"}, []string{"b", "c"})); s.Results[0].Err != nil {
		t.Error(s.Results[0].Err)
	}
	if got := names(t, dir); !slices.Equal(got, []string{"b", "c"}) {
		t.Errorf("got %v", got)
	}
}

// Whatever happens in between, nothing is lost, a temporary name is reported,
// and it can all be undone afterwards.
func TestRenamesInterruptedAnywhere(t *testing.T) {
	for _, test := range renameCases {
		for step := 1; step <= 6; step++ {
			for _, intruder := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s step %d intruder %v", test, step, intruder), func(t *testing.T) {
					from, to := pairs(test)
					dir := filled(t, from...)
					before := contents(t, dir)
					inTheWay := ""
					stop := hookRenames(t, func(n int, _, to string) error {
						if n != step {
							return nil
						}
						if !intruder {
							return errors.New("disk error")
						}
						if !exists(to) {
							inTheWay = to
							write(t, to, "intruder")
						}
						return nil
					})
					s := waitNames(t, StartRenames(dir, from, to))
					stop()

					after := contents(t, dir)
					if inTheWay != "" {
						if after[filepath.Base(inTheWay)] != "intruder" {
							t.Fatalf("overwrote the new file: %v", after)
						}
						os.Remove(inTheWay)
						delete(after, filepath.Base(inTheWay))
					}
					if got := slices.Sorted(maps.Values(after)); !slices.Equal(got, slices.Sorted(maps.Values(before))) {
						t.Fatalf("something was lost: %v", after)
					}
					if len(s.Results) != len(from) {
						t.Errorf("%d results: %+v", len(s.Results), s.Results)
					}
					for _, r := range s.Results {
						now := r.Src
						if r.Dst != "" {
							now = r.Dst
						}
						if after[filepath.Base(now)] != filepath.Base(r.Src) {
							t.Errorf("%s should be at %s: %v", r.Src, now, after)
						}
						if r.Dst != "" && r.Err != nil && !strings.Contains(r.Err.Error(), "is now called "+filepath.Base(r.Dst)) {
							t.Errorf("the temporary name isn't reported: %v", r.Err)
						}
					}
					for name := range after {
						reported := slices.ContainsFunc(s.Results, func(r TransferResult) bool {
							return r.Err != nil && filepath.Base(r.Dst) == name
						})
						if strings.HasPrefix(name, "navcd-") && (!reported || !intruder) {
							t.Errorf("%s was left: %+v", name, s.Results)
						}
					}

					for _, r := range waitNames(t, StartRestoreNames(madeMoves(s))).Results {
						if r.Err != nil {
							t.Error(r.Err)
						}
					}
					if got := contents(t, dir); !maps.Equal(got, before) {
						t.Errorf("undone to %v", got)
					}
				})
			}
		}
	}
}

func TestInterruptedUndoOfRenamesCanBeRetried(t *testing.T) {
	for _, test := range renameCases {
		for step := 1; step <= 6; step++ {
			from, to := pairs(test)
			dir := filled(t, from...)
			before := contents(t, dir)
			moves := madeMoves(waitNames(t, StartRenames(dir, from, to)))
			inTheWay := ""
			stop := hookRenames(t, func(n int, _, to string) error {
				if n == step && !exists(to) {
					inTheWay = to
					write(t, to, "intruder")
				}
				return nil
			})
			results := waitNames(t, StartRestoreNames(moves)).Results
			stop()
			if inTheWay != "" {
				if read(t, inTheWay) != "intruder" {
					t.Fatalf("%s step %d: overwrote the new file", test, step)
				}
				os.Remove(inTheWay)
			}
			var left []Moved
			for _, m := range moves {
				i := slices.IndexFunc(results, func(r TransferResult) bool { return r.Src == m.To })
				if r := results[i]; r.Err != nil {
					if r.Dst != "" {
						m.To = r.Dst // a temporary name
					}
					left = append(left, m)
				}
			}
			waitNames(t, StartRestoreNames(left))
			if got := contents(t, dir); !maps.Equal(got, before) {
				t.Errorf("%s step %d: undone to %v", test, step, got)
			}
		}
	}
}

func TestUndoingRenamesNeverOverwrites(t *testing.T) {
	dir := filled(t, "a", "b", "c", "d")
	from, to := pairs("a>b b>a c>x d>y")
	moves := madeMoves(waitNames(t, StartRenames(dir, from, to)))
	write(t, filepath.Join(dir, "c"), "new")
	write(t, filepath.Join(dir, "other"), "unrelated")
	os.Rename(filepath.Join(dir, "other"), filepath.Join(dir, "y"))

	failed := 0
	for _, r := range waitNames(t, StartRestoreNames(moves)).Results {
		if r.Err != nil {
			failed++
		}
	}
	want := map[string]string{"a": "a", "b": "b", "c": "new", "x": "c", "y": "unrelated"}
	if got := contents(t, dir); !maps.Equal(got, want) || failed != 2 {
		t.Errorf("got %v, %d failed", got, failed)
	}
}

func TestStoppingRenames(t *testing.T) {
	// A swap that has started is completed.
	for test, want := range map[string]map[string]string{
		"a>x b>y":         {"x": "a", "b": "b"},
		"a>b b>a c>x":     {"a": "b", "b": "a", "c": "c"},
		"a>b b>c c>d d>x": {"a": "a", "b": "b", "c": "c", "x": "d"},
	} {
		from, to := pairs(test)
		dir := filled(t, from...)
		var r *Renames
		started := make(chan struct{})
		hookRenames(t, func(int, string, string) error {
			<-started
			r.Cancel()
			return nil
		})
		r = StartRenames(dir, from, to)
		close(started)
		s := waitNames(t, r)
		if got := contents(t, dir); !maps.Equal(got, want) || !s.Cancelled {
			t.Errorf("%s: got %v, cancelled %v", test, got, s.Cancelled)
		}
	}
}

func TestRenameNewDoesNotOverwrite(t *testing.T) {
	for name, rename := range map[string]func(string, string) error{"one step": renameNew, "two steps": checkThenRename} {
		dir := filled(t, "a", "b")
		a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
		if err := rename(a, b); !errors.Is(err, os.ErrExist) || read(t, b) != "b" {
			t.Errorf("%s: %v", name, err)
		}
		os.Remove(b)
		if err := rename(a, b); err != nil || read(t, b) != "a" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// HFS+ lists a composed \u00e5 as an a followed by a ring. Here the folder is only
// said to do so, by hiding the composed names from what's read.
func TestSwapOfNamesThatAreListedInAnotherWay(t *testing.T) {
	typed, listed := []string{"bl\u00e5", "caf\u00e9"}, []string{"bla\u030a", "cafe\u0301"}
	dir := filled(t, typed...)
	for i := range typed {
		if other := filepath.Join(dir, listed[i]); !exists(other) {
			if err := os.Link(filepath.Join(dir, typed[i]), other); err != nil {
				t.Skip("hard links not supported:", err)
			}
		}
	}
	f, err := readNames(dir)
	if err != nil {
		t.Fatal(err)
	}
	f.names, f.folded = map[string]bool{}, map[string][]string{}
	for i, name := range listed {
		f.names[name] = true
		f.folded[paths.Fold(name)] = []string{name}
		if got := f.listed(typed[i]); got != name {
			t.Errorf("%q is listed as %q, want %q", typed[i], got, name)
		}
	}
	if got := f.listed("gone"); got != "gone" {
		t.Errorf("got %q", got)
	}

	a, b := filepath.Join(dir, typed[0]), filepath.Join(dir, typed[1])
	if got := waitsFor(f, []Moved{{From: a, To: b}, {From: b, To: a}}); !slices.Equal(got, []int{1, 0}) {
		t.Errorf("they wait for %v", got)
	}
}

func TestRenamesReportListedNames(t *testing.T) {
	for _, test := range []string{"a>bl\u00e5 b>caf\u00e9", "bl\u00e5>caf\u00e9 caf\u00e9>bl\u00e5", "a>bl\u00e5 bl\u00e5>caf\u00e9 caf\u00e9>a"} {
		from, to := pairs(test)
		dir := filled(t, from...)
		f, err := readNames(dir)
		if err != nil {
			t.Fatal(err)
		}
		for i := range from {
			from[i] = f.listed(from[i])
		}
		before := contents(t, dir)
		s := waitNames(t, StartRenames(dir, from, to))
		after := contents(t, dir)
		for _, r := range s.Results {
			if got := after[filepath.Base(r.Dst)]; r.Err != nil || got != before[filepath.Base(r.Src)] || r.Moved.To != r.Dst {
				t.Errorf("%q: %+v holds %q", test, r, got)
			}
		}
		for _, r := range waitNames(t, StartRestoreNames(madeMoves(s))).Results {
			if r.Err != nil {
				t.Errorf("%q: undo: %v", test, r.Err)
			}
		}
		if got := contents(t, dir); !maps.Equal(got, before) {
			t.Errorf("%q: undone to %q", test, got)
		}
	}
}

// Whether letters like these are the same depends on the disk, so only that can
// tell. TestSimilarNewNames is for the common ones.
func TestLettersThatDisksDisagreeOn(t *testing.T) {
	for _, pair := range [][2]string{{"ß", "SS"}, {"σ", "ς"}, {"s", "ſ"}, {"fi", "\ufb01"}, {"\u13a0", "\uab70"}} {
		probe := t.TempDir()
		write(t, filepath.Join(probe, pair[0]), "")
		same := exists(filepath.Join(probe, pair[1]))

		dir := filled(t, "a", "b")
		if err := CheckRenames(dir, []string{"a", "b"}, pair[:]); same != (err != nil) {
			t.Errorf("%+q: same name on disk: %v, but got %v", pair, same, err)
		}
		if got := names(t, dir); !slices.Equal(got, []string{"a", "b"}) {
			t.Errorf("checking left %q", got)
		}

		// One that's there already, and stays or gets another name.
		write(t, filepath.Join(dir, pair[0]), pair[0])
		if err := CheckRenames(dir, []string{"a"}, pair[1:]); same != (err != nil) {
			t.Errorf("%+q: same name on disk: %v, but got %v", pair, same, err)
		}
		s := waitNames(t, StartRenames(dir, []string{"a", pair[0]}, []string{pair[1], "c"}))
		for _, r := range s.Results {
			if r.Err != nil {
				t.Errorf("%+q: %v", pair, r.Err)
			}
		}
		if got := contents(t, dir); got["c"] != pair[0] || got[pair[1]] != "a" {
			t.Errorf("%+q: got %+q", pair, got)
		}
	}
}

func TestRenameProblemsDoNotShowPaths(t *testing.T) {
	dir := filled(t, "a")
	err := CheckRenames(dir, []string{"a"}, []string{strings.Repeat("n", 300)})
	if err == nil || strings.Contains(err.Error(), "nnn") || strings.Contains(err.Error(), dir) {
		t.Errorf("got %v", err)
	}
	if err := CheckRenames(dir, []string{"gone"}, []string{"x"}); !errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), dir) {
		t.Errorf("got %v", err)
	}
}
