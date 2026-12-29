package fs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func search(t *testing.T, root, query string) ([]Match, SearchStatus) {
	t.Helper()
	return searchWith(t, StartSearch(root, query, false, 1000, nil))
}

func searchWith(t *testing.T, s *Searcher) ([]Match, SearchStatus) {
	t.Helper()
	var out []Match
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		matches, status := s.Drain()
		out = append(out, matches...)
		if status.Done {
			return out, status
		}
	}
	t.Fatal("search didn't finish")
	return nil, SearchStatus{}
}

// where writes matches as "path:line".
func where(matches []Match) []string {
	var out []string
	for _, m := range matches {
		out = append(out, fmt.Sprintf("%s:%d", filepath.ToSlash(m.Rel), m.Line))
	}
	return out
}

// marked returns the part of the text that Positions point at.
func marked(m Match) string {
	text := []rune(m.Text)
	var out []rune
	for _, p := range m.Positions {
		out = append(out, text[p])
	}
	return string(out)
}

func TestSearchComparesText(t *testing.T) {
	const composed, decomposed = "bl\u00e5b\u00e6r", "bla\u030ab\u00e6r"
	for _, c := range []struct {
		query, content string
		want           string // what's highlighted, or empty for no match
	}{
		{"view", "a View here", "View"},
		{"View", "a View here", "View"},
		{"View", "a view here", ""},
		{"a.c", "abc", ""}, // not a regular expression
		{"a.c", "xa.c", "a.c"},
		{composed, "x " + decomposed, composed},
		{decomposed, "x " + composed, composed},
		{decomposed, decomposed, composed},
		{composed, "BL\u00c5B\u00c6R", "BL\u00c5B\u00c6R"},
		{"BL\u00c5", composed, ""},
		{"BLA\u030a", "BL\u00c5B", "BL\u00c5"},
		{"bla", decomposed, ""}, // starts with those bytes, but it's another letter
		{"end", decomposed + " " + decomposed + " the END", "END"},
		// These change length in lower case.
		{"end", "\u212a\u023a\u0130 End", "End"},
		{"k", "300 \u212a", "K"},
		{"x", "", ""},
		{"a\nb", "a\nb", ""},
		{"b", "a\xc3", ""},
		{"\u6f22", "\u5b57\u6f22\u5b57", "\u6f22"},
	} {
		root := t.TempDir()
		write(t, filepath.Join(root, "f"), c.content)
		matches, _ := search(t, root, c.query)
		if len(matches) != min(len(c.want), 1) {
			t.Errorf("%q in %q: %+v", c.query, c.content, matches)
		} else if c.want != "" && marked(matches[0]) != c.want {
			t.Errorf("%q in %q: marked %q", c.query, c.content, marked(matches[0]))
		}
	}
}

func TestSearchEmptyQuery(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "f"), "text")
	matches, status := StartSearch(root, "", false, 10, nil).Drain()
	if len(matches) != 0 || status != (SearchStatus{Done: true}) {
		t.Errorf("%v %+v", matches, status)
	}
}

func TestSearchLineNumbers(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "f")
	filler := strings.Repeat("something else\n", 3*previewBytes/15) // more than one read
	for content, want := range map[string][]int{
		"hit\r\n\r\nx hit hit\r\nhit":    {1, 3, 4},
		"\n\nhit\n":                      {3},
		"a\rhit\nhit":                    {1, 2}, // a lone CR isn't a line break
		"\u00e5\nhit\n\u00e5 hit\n\nhit": {2, 3, 5},
		filler + "hit\n" + filler + "\u00e5\nhit": {
			strings.Count(filler, "\n") + 1, 2*strings.Count(filler, "\n") + 3},
	} {
		write(t, path, content)
		matches, _ := search(t, root, "hit")
		var got []int
		for _, m := range matches {
			got = append(got, m.Line)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%.40q: lines %v, want %v", content, got, want)
		}
		// The preview has to agree, as it's scrolled to the match.
		if lines, truncated, err := ReadPreview(path, 1000); err != nil {
			t.Error(err)
		} else if !truncated {
			for _, m := range matches {
				if strings.TrimSpace(lines[m.Line-1]) != m.Text {
					t.Errorf("line %d is %q in the preview, not %q", m.Line, lines[m.Line-1], m.Text)
				}
			}
		}
	}
}

func TestSearchLongLines(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "f")
	for _, size := range []int{0, 10, 150, 1000, previewBytes - 2, 5*previewBytes + 7} {
		for _, letter := range []string{"x", "\u00e5"} {
			filler := strings.Repeat(letter, size)
			write(t, path, "first\n"+filler+"NEEDLE"+filler+"\nneedle")
			matches, _ := search(t, root, "needle")
			if !slices.Equal(where(matches), []string{"f:2", "f:3"}) {
				t.Fatalf("%d of %s: %v", size, letter, where(matches))
			}
			m := matches[0]
			if n := utf8.RuneCountInString(m.Text); marked(m) != "NEEDLE" || n > maxMatchText+2 {
				t.Errorf("%d of %s: marked %q in %d characters", size, letter, marked(m), n)
			}
			if cut := strings.HasPrefix(m.Text, "…") && strings.HasSuffix(m.Text, "…"); cut != (size >= 150) {
				t.Errorf("%d of %s: %q", size, letter, m.Text)
			}
		}
	}

	write(t, path, strings.Repeat("y", 1000))
	if m, _ := search(t, root, strings.Repeat("y", 500)); len(m) != 1 || len(m[0].Positions) != maxMatchText {
		t.Errorf("a query longer than what's shown: %+v", m)
	}
	// All of these spaces are trimmed away, along with the match.
	write(t, path, strings.Repeat("y", 300)+strings.Repeat(" ", 500)+"\t")
	if m, _ := search(t, root, " \t"); len(m) != 1 || len(m[0].Positions) != 0 {
		t.Errorf("a match in the space at the end: %+v", m)
	}
	write(t, path, "  \t  ")
	if m, _ := search(t, root, "\t"); len(m) != 1 || m[0].Text != "" {
		t.Errorf("a line of only space: %+v", m)
	}
}

func TestSearchTextIsSafeToShow(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "f"), "\t \x1b[31mred\x1b]0;title\x07\tthe\tend\u009b\r\n")
	matches, _ := search(t, root, "the\tend")
	if len(matches) != 1 {
		t.Fatalf("%+v", matches)
	}
	if m := matches[0]; m.Text != "·[31mred·]0;title·    the    end·" || marked(m) != "the    end" {
		t.Errorf("%q, marked %q", m.Text, marked(m))
	}
}

func TestSearchSkipsBinaryAndLargeFiles(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "binary"), "hit\x00")
	write(t, filepath.Join(root, "latin1"), "hit bl\xe5 hit")
	write(t, filepath.Join(root, "text"), "hit")
	// The first read ends in the middle of a letter.
	write(t, filepath.Join(root, "cut"), strings.Repeat("a", previewBytes-1)+"\u00e5\nhit")
	write(t, filepath.Join(root, "large"), "hit"+strings.Repeat("\n", maxSearchBytes-2))
	write(t, filepath.Join(root, "largest"), "hit"+strings.Repeat("\n", maxSearchBytes-3))
	matches, status := search(t, root, "hit")
	if got := where(matches); !slices.Equal(got, []string{"cut:2", "largest:1", "text:1"}) {
		t.Errorf("%v", got)
	}
	if status != (SearchStatus{Done: true, Files: 3, Large: 1}) {
		t.Errorf("%+v", status)
	}
}

func TestSearchUsesTheSameFilesAsFind(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"a", ".hidden", "sub/dist", "sub/b", "node_modules/c", ".git/config"} {
		tree(t, root, f)
		write(t, filepath.Join(root, f), "hit")
	}
	lookup := ignore(map[string][]string{root: {"sub/dist"}})
	if err := os.Symlink("a", filepath.Join(root, "link")); err != nil {
		t.Log("symlinks not supported:", err)
	}
	matches, status := searchWith(t, StartSearch(root, "hit", false, 100, lookup))
	if got := where(matches); !slices.Equal(got, []string{"a:1", "sub/b:1"}) || !status.Ignored {
		t.Errorf("%v %+v", got, status)
	}
	matches, status = searchWith(t, StartSearch(root, "hit", true, 100, lookup))
	if got := where(matches); !slices.Equal(got, []string{".hidden:1", "a:1", "sub/b:1", "sub/dist:1"}) || status.Ignored {
		t.Errorf("with hidden files: %v %+v", got, status)
	}
}

func TestSearchCountsUnreadable(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("needs a normal Unix user")
	}
	root := t.TempDir()
	tree(t, root, "folder/x", "file", "open")
	write(t, filepath.Join(root, "file"), "hit")
	write(t, filepath.Join(root, "open"), "hit")
	for _, name := range []string{"folder", "file"} {
		os.Chmod(filepath.Join(root, name), 0)
		defer os.Chmod(filepath.Join(root, name), 0755)
	}
	matches, status := search(t, root, "hit")
	if !slices.Equal(where(matches), []string{"open:1"}) || status.Unreadable != 2 {
		t.Errorf("%v %+v", where(matches), status)
	}
}

func TestSearchLimits(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "a"), strings.Repeat("hit\n", maxPerFile+5))
	write(t, filepath.Join(root, "b"), strings.Repeat("hit\n", maxPerFile))
	const total = 2 * maxPerFile
	for limit, truncated := range map[int]bool{0: true, 1: true, total - 1: true, total: false, total + 1: false} {
		matches, status := searchWith(t, StartSearch(root, "hit", false, limit, nil))
		if len(matches) != min(limit, total) || status.Truncated != truncated {
			t.Errorf("limit %d: %d matches, %+v", limit, len(matches), status)
		}
		if limit >= total && status.Capped != 1 {
			t.Errorf("limit %d: %+v", limit, status)
		}
	}
}

func TestSearchOrder(t *testing.T) {
	root := t.TempDir()
	var want []string
	for i := range 300 {
		name := fmt.Sprintf("f%03d", i)
		// Every tenth takes longer to read.
		write(t, filepath.Join(root, name), strings.Repeat("\n", (i%10/9)*1_000_000)+"hit")
		want = append(want, fmt.Sprintf("%s:%d", name, (i%10/9)*1_000_000+1))
	}
	if matches, _ := search(t, root, "hit"); !slices.Equal(where(matches), want) {
		t.Errorf("got %v", where(matches))
	}
}

func TestSlowFileDoesNotHoldBackTheRest(t *testing.T) {
	old := slowFile
	slowFile = 50 * time.Millisecond
	t.Cleanup(func() { slowFile = old })

	root := t.TempDir()
	write(t, filepath.Join(root, "a"), strings.Repeat("x", 2*previewBytes)+"hit")
	write(t, filepath.Join(root, "b"), "hit")
	// "a" has a long line, so it waits for as long as this test holds the slot.
	held := make(chan struct{})
	s := StartSearch(root, "hit", false, 100, func(context.Context, string) map[string]bool {
		<-held
		return nil
	})
	defer s.Stop()
	s.long <- struct{}{}
	close(held)

	var got []Match
	for deadline := time.Now().Add(5 * time.Second); len(got) == 0; time.Sleep(time.Millisecond) {
		var status SearchStatus
		if got, status = s.Drain(); status.Done || time.Now().After(deadline) {
			t.Fatalf("%v %+v", got, status)
		}
	}
	<-s.long
	rest, _ := searchWith(t, s)
	if got := where(append(got, rest...)); !slices.Equal(got, []string{"b:1", "a:1"}) {
		t.Errorf("%v", got)
	}
}

func TestStopSearchAtAnyTimeLeavesNoGoroutines(t *testing.T) {
	root := t.TempDir()
	for i := range 200 {
		tree(t, root, fmt.Sprintf("d%d/f%d", i%7, i))
		write(t, filepath.Join(root, fmt.Sprintf("d%d/f%d", i%7, i)), strings.Repeat("hit\nmiss\n", 1+i*50))
	}
	// These compete for the memory for long lines.
	for i := range 10 {
		write(t, filepath.Join(root, fmt.Sprintf("long%d", i)), strings.Repeat("x", 4*previewBytes))
	}
	before := runtime.NumGoroutine()
	for i := range 100 {
		s := StartSearch(root, "hit", false, 1+i*37%5000, nil)
		time.Sleep(time.Duration(i%20) * 500 * time.Microsecond)
		s.Stop()
		s.Stop() // stopping twice is harmless
		searchWith(t, s)
	}
	for deadline := time.Now().Add(5 * time.Second); runtime.NumGoroutine() > before; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d goroutines left behind", runtime.NumGoroutine()-before)
		}
	}
}

func BenchmarkSearch(b *testing.B) {
	for name, line := range map[string]string{
		"ascii":  "\tif err := Something(value, other); err != nil { return err }\n",
		"accent": "\tif err := Something(value, bl\u00e5b\u00e6r); err != nil { return err }\n",
	} {
		root := b.TempDir()
		const files = 10_000
		content := []byte(strings.Repeat(line, 160)) // about 10 KB
		for i := range files {
			dir := filepath.Join(root, fmt.Sprintf("d%d", i/100))
			os.MkdirAll(dir, 0755)
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.go", i)), content, 0644); err != nil {
				b.Fatal(err)
			}
		}
		for _, query := range []string{"not there", "Not There"} {
			b.Run(name+"/"+query, func(b *testing.B) {
				b.SetBytes(int64(files * len(content)))
				b.ReportAllocs()
				for b.Loop() {
					s := StartSearch(root, query, false, 1000, nil)
					for {
						if _, status := s.Drain(); status.Done {
							if status.Files != files {
								b.Fatalf("%+v", status)
							}
							break
						}
						time.Sleep(time.Millisecond)
					}
				}
			})
		}
	}
}

func TestSearchDoesNotDownloadFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "here.txt"), "needle")
	write(t, filepath.Join(dir, "cloud.txt"), "needle")
	isOnline = func(info os.FileInfo) bool { return info.Name() == "cloud.txt" }
	defer func() { isOnline = onlineOnly }()

	s := StartSearch(dir, "needle", false, 10, nil)
	var found []Match
	status := SearchStatus{}
	for deadline := time.Now().Add(10 * time.Second); !status.Done; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("search didn't finish")
		}
		var matches []Match
		matches, status = s.Drain()
		found = append(found, matches...)
	}
	if len(found) != 1 || found[0].Rel != "here.txt" || status.Online != 1 || status.Files != 1 {
		t.Errorf("got %+v, %+v", found, status)
	}
}
