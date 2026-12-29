package fs

import (
	"errors"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// snapshot returns what each file in dir holds, and what's in the one file of
// each folder.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, name := range names(t, dir) {
		path := filepath.Join(dir, name)
		if info, err := os.Lstat(path); err != nil {
			t.Fatal(err)
		} else if info.IsDir() {
			out[name] = "folder " + read(t, filepath.Join(path, "inner"))
		} else {
			out[name] = read(t, path)
		}
	}
	return out
}

// Random renames, with failures and new files at random moments. Nothing is
// ever lost or overwritten, results match the disk, and undoing gets back to
// where it started.
func TestRandomRenames(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	pool := []string{"a", "b", "c", "d", "A", "B", " x", "x ", "-r", "--", "'q'", "😀", ".h", "1"}
	old := renameExclusive
	defer func() { renameExclusive = old }()

	for it := 0; it < 500; it++ {
		renameExclusive = old
		dir := filepath.Join(t.TempDir(), "d")
		os.Mkdir(dir, 0755)
		for _, i := range rng.Perm(len(pool))[:2+rng.IntN(6)] {
			path := filepath.Join(dir, pool[i])
			if exists(path) { // another spelling of it
				continue
			}
			content := strconv.Itoa(i)
			if rng.IntN(4) == 0 {
				os.Mkdir(path, 0755)
				path = filepath.Join(path, "inner")
			}
			write(t, path, content)
		}
		before := snapshot(t, dir)

		all := slices.Sorted(maps.Keys(before))
		rng.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
		chosen := all[:1+rng.IntN(len(all))]
		targets := slices.Clone(chosen)
		rng.Shuffle(len(targets), func(i, j int) { targets[i], targets[j] = targets[j], targets[i] })
		changeCase := rng.IntN(5) == 0
		var from, to []string
		for i, name := range targets {
			switch {
			case changeCase:
				name = swapCase(chosen[i])
			case rng.IntN(5) == 0:
				name = pool[rng.IntN(len(pool))] + []string{"", "n"}[rng.IntN(2)]
			}
			if name != chosen[i] {
				from, to = append(from, chosen[i]), append(to, name)
			}
		}
		if len(from) == 0 {
			continue
		}

		// 0: nothing goes wrong, 1: renames fail, 2: files appear in between
		trouble := rng.IntN(3)
		intruders := map[string]bool{} // by content
		renameExclusive = func(src, dst string) error {
			if rng.IntN(5) == 0 {
				switch trouble {
				case 1:
					return errors.New("disk error")
				case 2:
					path := dst
					if rng.IntN(2) == 0 {
						path = filepath.Join(dir, pool[rng.IntN(len(pool))])
					}
					if !exists(path) {
						content := "intruder " + strconv.Itoa(len(intruders))
						intruders[content] = true
						write(t, path, content)
					}
				}
			}
			return old(src, dst)
		}
		// lost checks that everything in was is still there once.
		lost := func(was map[string]string) {
			t.Helper()
			now := snapshot(t, dir)
			want := slices.Collect(maps.Values(was))
			for content := range intruders {
				want = append(want, content)
			}
			slices.Sort(want)
			if !slices.Equal(slices.Sorted(maps.Values(now)), want) {
				t.Fatalf("%d: %q to %q: was %q, now %q", it, from, to, was, now)
			}
		}
		removeIntruders := func() {
			for name, content := range snapshot(t, dir) {
				if intruders[content] {
					os.Remove(filepath.Join(dir, name))
				}
			}
			clear(intruders)
		}

		refused := CheckRenames(dir, from, to) != nil
		s := waitNames(t, StartRenames(dir, from, to))
		lost(before)
		after := snapshot(t, dir)
		if refused {
			if !maps.Equal(after, before) {
				t.Fatalf("%d: %q to %q was refused, but now %q", it, from, to, after)
			}
			continue
		}
		if len(s.Results) != len(from) {
			t.Fatalf("%d: %q to %q: results %+v", it, from, to, s.Results)
		}
		for _, r := range s.Results {
			name := filepath.Base(r.Src)
			i := slices.Index(from, name)
			now := name
			if r.Dst != "" {
				now = filepath.Base(r.Dst)
			}
			if after[now] != before[name] {
				t.Fatalf("%d: %q should be called %q: %q", it, name, now, after)
			}
			if r.Err == nil && now != to[i] || r.Err != nil && r.Dst != "" && !strings.Contains(r.Err.Error(), now) {
				t.Fatalf("%d: %q to %q: result %+v", it, from, to, r)
			}
			if r.Err != nil && trouble == 0 {
				t.Fatalf("%d: %q to %q: %v", it, from, to, r.Err)
			}
		}
		reported := map[string]bool{}
		for _, r := range s.Results {
			reported[filepath.Base(r.Dst)] = true
		}
		for name, content := range after {
			if strings.HasPrefix(name, "navcd-") && !intruders[content] && !reported[name] {
				t.Fatalf("%d: %s wasn't reported", it, name)
			}
		}

		// Undo, which can also run into trouble, and retry what's left.
		removeIntruders()
		left := madeMoves(s)
		for round := 0; len(left) > 0; round++ {
			if round == 1 {
				trouble = 0
			} else if round > 2 {
				t.Fatalf("%d: %q to %q: can't undo %+v", it, from, to, left)
			}
			was := snapshot(t, dir)
			results := waitNames(t, StartRestoreNames(left)).Results
			lost(was)
			removeIntruders()
			var next []Moved
			for _, m := range left {
				i := slices.IndexFunc(results, func(r TransferResult) bool { return r.Src == m.To })
				if r := results[i]; r.Err != nil {
					if r.Dst != "" {
						m.To = r.Dst // a temporary name
					}
					next = append(next, m)
				}
			}
			left = next
		}
		if got := snapshot(t, dir); !maps.Equal(got, before) {
			t.Fatalf("%d: %q to %q: undone to %q, was %q", it, from, to, got, before)
		}
	}
}
