package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
)

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	os.MkdirAll(filepath.Dir(path), 0755)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

// findText searches for query and waits for the results.
func findText(t *testing.T, m *Model, query string) {
	t.Helper()
	m.Update(keys("T"))
	m.Update(keys(query))
	for deadline := time.Now().Add(5 * time.Second); !m.picker.text.status.Done; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("search didn't finish")
		}
		m.Update(textTickMsg{m.picker.id}) // the first one is the pause in typing
	}
}

// loadSelected does what the command from syncPreview does.
func loadSelected(m *Model) {
	data := loadPreview(m.preview.path, false, m.showHidden, m.sortMode, m.reversed)
	m.Update(previewLoadedMsg{m.preview.id, data})
}

func numbered(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "line-%d.\n", i)
	}
	return b.String()
}

// fakeSearch delivers what a test puts in it.
type fakeSearch struct {
	query   string
	found   []fs.Match
	status  fs.SearchStatus
	stopped bool
}

func (f *fakeSearch) Drain() ([]fs.Match, fs.SearchStatus) {
	found := f.found
	f.found = nil
	return found, f.status
}

func (f *fakeSearch) Stop() { f.stopped = true }

// fakeSearches replaces the search, and returns the ones that are started.
func fakeSearches(t *testing.T) *[]*fakeSearch {
	t.Helper()
	old := startSearch
	t.Cleanup(func() { startSearch = old })
	var started []*fakeSearch
	startSearch = func(_, query string, _ bool) textSearcher {
		started = append(started, &fakeSearch{query: query})
		return started[len(started)-1]
	}
	return &started
}

func TestFindTextOpensFileAtTheLine(t *testing.T) {
	m, dir := newTestModel(t, 3)
	writeFile(t, dir, "sub/deep/a.txt", "nothing")
	writeFile(t, dir, "sub/deep/long.txt", numbered(100))

	findText(t, m, "LINE-50.")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "no matches for “LINE-50.”") {
		t.Errorf("upper case should have to match:\n%s", v)
	}
	press(m, tea.KeyEsc)
	findText(t, m, "ine-50.")
	v := ansi.Strip(m.View())
	for _, want := range []string{filepath.Join("sub", "deep", "long.txt") + ":50  line-50.", " 1/1 match  5 files searched", "Search text:"} {
		if !strings.Contains(v, want) {
			t.Errorf("%q not in:\n%s", want, v)
		}
	}

	press(m, tea.KeyEnter)
	if m.CurrentPath != filepath.Join(dir, "sub", "deep") || selectedName(m) != "long.txt" || m.mode != modeNormal {
		t.Fatalf("opened %s, selected %q, mode %d", m.CurrentPath, selectedName(m), m.mode)
	}
	if m.preview.offset != 0 {
		t.Error("scrolled before the preview has loaded")
	}
	loadSelected(m)
	if want := 49 - m.previewRows()/3; m.preview.offset != want || !strings.Contains(ansi.Strip(m.View()), " 50 line-50.") {
		t.Errorf("offset %d, want %d:\n%s", m.preview.offset, want, ansi.Strip(m.View()))
	}

	m.Update(keys("-"))
	if m.CurrentPath != dir {
		t.Errorf("back went to %s", m.CurrentPath)
	}
}

func TestMatchingLineIsMarked(t *testing.T) {
	old := renderer.ColorProfile()
	renderer.SetColorProfile(termenv.ANSI256)
	defer renderer.SetColorProfile(old)
	m, dir := newTestModel(t, 0)
	writeFile(t, dir, "a.txt", "one\ntwo\nthree\n")
	findText(t, m, "two")
	press(m, tea.KeyEnter)
	loadSelected(m)
	if v := m.View(); !strings.Contains(v, keyStyle.Render("  2 ")) || !strings.Contains(v, lineNoStyle.Render("  1 ")) {
		t.Errorf("got %q", v)
	}
}

func TestWantedLineIsClampedAndForgotten(t *testing.T) {
	m, dir := newTestModel(t, 0)
	writeFile(t, dir, "a.txt", numbered(previewMaxLines+500))
	writeFile(t, dir, "b.txt", numbered(100))

	// Further down than the preview goes.
	findText(t, m, "line-2400.")
	press(m, tea.KeyEnter)
	loadSelected(m)
	if want := previewMaxLines - m.previewRows(); m.preview.offset != want {
		t.Errorf("offset %d, want %d", m.preview.offset, want)
	}

	// Reading the folder again before the preview has loaded keeps the line.
	findText(t, m, "line-1200.")
	press(m, tea.KeyEnter)
	m.reload("")
	m.Update(nil)
	loadSelected(m)
	if m.preview.line != 1200 {
		t.Errorf("line %d after a reload", m.preview.line)
	}

	// Moving on before it has loaded doesn't.
	findText(t, m, "line-1200.")
	press(m, tea.KeyEnter, tea.KeyDown)
	loadSelected(m)
	if selectedName(m) != "b.txt" || m.preview.offset != 0 || m.preview.line != 0 {
		t.Errorf("%s has offset %d, line %d", selectedName(m), m.preview.offset, m.preview.line)
	}
	press(m, tea.KeyUp)
	loadSelected(m)
	if m.preview.offset != 0 || m.preview.line != 0 {
		t.Errorf("back again: offset %d, line %d", m.preview.offset, m.preview.line)
	}
}

func TestOpeningMatchWithoutRoomForPreview(t *testing.T) {
	m, dir := newTestModel(t, 0)
	writeFile(t, dir, "sub/a.txt", numbered(100))
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	findText(t, m, "line-50.")
	press(m, tea.KeyEnter)
	if selectedName(m) != "a.txt" {
		t.Errorf("selected %q", selectedName(m))
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	loadSelected(m)
	if m.preview.offset != 0 {
		t.Errorf("scrolled to %d later on", m.preview.offset)
	}
}

func TestFindTextInHiddenAndFilteredFiles(t *testing.T) {
	m, dir := newTestModel(t, 2)
	writeFile(t, dir, ".secret", "the needle")
	findText(t, m, "needle")
	if len(m.picker.matches) != 0 {
		t.Error("searched hidden files")
	}
	press(m, tea.KeyEsc)

	m.Update(keys("."))
	m.filter = "file00"
	m.refreshVisible("")
	findText(t, m, "needle")
	press(m, tea.KeyEnter)
	if selectedName(m) != ".secret" || m.filter != "" {
		t.Errorf("selected %q, filter %q", selectedName(m), m.filter)
	}
	loadSelected(m)
	if m.preview.line != 1 {
		t.Errorf("line %d", m.preview.line)
	}
}

func TestMatchInDeletedFile(t *testing.T) {
	m, dir := newTestModel(t, 0)
	writeFile(t, dir, "sub/a.txt", "needle")
	writeFile(t, dir, "sub/b.txt", "other")
	findText(t, m, "needle")
	os.Remove(filepath.Join(dir, "sub", "a.txt"))
	press(m, tea.KeyEnter)
	if m.mode != modeNormal || m.message != "a.txt no longer exists" || m.goToLine.line != 0 {
		t.Errorf("mode %d, msg %q, line %d", m.mode, m.message, m.goToLine.line)
	}

	// If the folder is gone too, the list stays open.
	m, dir = newTestModel(t, 0)
	writeFile(t, dir, "gone/a.txt", "needle")
	findText(t, m, "needle")
	os.RemoveAll(filepath.Join(dir, "gone"))
	press(m, tea.KeyEnter)
	if m.mode != modeFindText || !m.messageErr || len(m.picker.matches) != 1 {
		t.Errorf("mode %d, msg %q", m.mode, m.message)
	}
}

func TestSlowTextSearch(t *testing.T) {
	searches := fakeSearches(t)
	m, _ := newTestModel(t, 0)
	shows := func(want string) {
		t.Helper()
		if v := ansi.Strip(m.View()); !strings.Contains(v, want) {
			t.Errorf("%q not in:\n%s", want, v)
		}
	}
	m.Update(keys("T"))
	shows("type to search inside files here and in subfolders")
	m.Update(keys("a"))
	m.Update(textTickMsg{m.picker.id - 1})
	shows("press ↵ to search for one character")
	if len(*searches) != 0 {
		t.Fatal("searched for a single character by itself")
	}

	m.Update(keys("b"))
	paused := m.picker.id
	shows("searching…")
	m.Update(keys("c"))
	m.Update(textTickMsg{paused})
	if len(*searches) != 0 {
		t.Fatal("searched before the typing stopped")
	}
	m.Update(textTickMsg{m.picker.id})
	if len(*searches) != 1 || (*searches)[0].query != "abc" {
		t.Fatalf("started %d", len(*searches))
	}
	s := (*searches)[0]
	s.found = []fs.Match{{Rel: "z", Line: 1, Text: "abc"}, {Rel: "y", Line: 7, Text: "abc"}}
	m.Update(textTickMsg{m.picker.id})
	shows(" 1/2 matches  searching… · 0 files searched")
	press(m, tea.KeyDown)
	s.found, s.status = []fs.Match{{Rel: "a", Line: 1, Text: "abc"}}, fs.SearchStatus{Files: 3}
	m.Update(textTickMsg{m.picker.id})
	if item, _ := m.picked(); item.label != "y:7" || len(m.picker.matches) != 3 {
		t.Errorf("selected %q of %d", item.label, len(m.picker.matches))
	}

	// Results for the old query must not end up among the new ones.
	old := m.picker.id
	press(m, tea.KeyBackspace)
	if !s.stopped || len(m.picker.matches) != 0 {
		t.Error("the old search goes on")
	}
	m.Update(textTickMsg{m.picker.id})
	s.found = []fs.Match{{Rel: "late", Line: 1, Text: "abc"}}
	m.Update(textTickMsg{old})
	if len(*searches) != 2 || len(m.picker.matches) != 0 {
		t.Errorf("%d searches, %d matches", len(*searches), len(m.picker.matches))
	}

	press(m, tea.KeyEsc)
	if !(*searches)[1].stopped || m.mode != modeNormal {
		t.Error("esc didn't stop the search")
	}
	press(m, tea.KeyTab)
	m.Update(textTickMsg{old + 1})
	if len(m.picker.items) != 0 {
		t.Error("search results ended up in the jump list")
	}
}

func TestEnterSearchesRightAway(t *testing.T) {
	searches := fakeSearches(t)
	m, _ := newTestModel(t, 0)
	m.Update(keys("T"))
	press(m, tea.KeyEnter)
	if len(*searches) != 0 {
		t.Error("searched for nothing")
	}
	m.Update(keys("x"))
	press(m, tea.KeyEnter)
	m.Update(keys("y"))
	paused := m.picker.id
	press(m, tea.KeyEnter)
	m.Update(textTickMsg{paused})
	if len(*searches) != 2 || (*searches)[0].query != "x" || (*searches)[1].query != "xy" {
		t.Errorf("started %d", len(*searches))
	}
}

func TestTextSearchStopsWhenLeaving(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // keep the trash inside the test
	searches := fakeSearches(t)
	for name, leave := range map[string]func(m *Model, dir string){
		"ctrl+c": func(m *Model, _ string) { press(m, tea.KeyCtrlC) },
		"enter":  func(m *Model, _ string) { press(m, tea.KeyEnter) },
		"ctrl+c during a job": func(m *Model, _ string) {
			m.job = &transferJob{transfer: startTrash(nil)}
			press(m, tea.KeyCtrlC)
		},
		"renamed": func(m *Model, dir string) { m.followRename(filepath.Join(dir, "sub"), filepath.Join(dir, "new")) },
		"loaded":  func(m *Model, dir string) { m.loadDir(dir, "", nil) },
		"deleted": func(m *Model, dir string) {
			m.deleting = []string{filepath.Join(dir, "sub")}
			m.trash()
		},
	} {
		m, dir := newTestModel(t, 0)
		writeFile(t, dir, "sub/a.txt", "")
		m.navigate(filepath.Join(dir, "sub"), "")
		m.Update(keys("T"))
		m.Update(keys("abc"))
		m.Update(textTickMsg{m.picker.id})
		s := (*searches)[len(*searches)-1]
		s.found = []fs.Match{{Rel: "a.txt", Line: 1, Text: "abc"}}
		m.Update(textTickMsg{m.picker.id})
		if leave(m, dir); !s.stopped {
			t.Errorf("%s: the search goes on", name)
		}
		if !strings.HasPrefix(name, "ctrl+c") && m.mode != modeNormal {
			t.Errorf("%s: mode %d", name, m.mode)
		}
	}
}

func TestTextSearchFitsTerminal(t *testing.T) {
	searches := fakeSearches(t)
	m, _ := newTestModel(t, 0)
	m.Update(keys("T"))
	m.Update(keys("needle"))
	m.Update(textTickMsg{m.picker.id})
	at := func(text string) (positions []int) {
		before, _, _ := strings.Cut(text, "needle")
		for i := range len("needle") {
			positions = append(positions, len([]rune(before))+i)
		}
		return positions
	}
	path := strings.Repeat("long/", 40) + "blåbær.txt"
	for _, text := range []string{
		"needle", "a needle " + strings.Repeat("after ", 30), strings.Repeat("before ", 25) + "needle",
		strings.Repeat("漢字", 40) + "needle" + strings.Repeat("漢字", 40), strings.Repeat("👨‍👩‍👧", 30) + "needle",
	} {
		(*searches)[0].found = append((*searches)[0].found,
			fs.Match{Rel: path, Line: 1234, Text: text, Positions: at(text)},
			fs.Match{Rel: strings.Repeat("漢字/", 40) + "a\nb", Line: 1, Text: text, Positions: at(text)})
	}
	(*searches)[0].found = append((*searches)[0].found, fs.Match{Rel: "a", Line: 1})
	m.Update(textTickMsg{m.picker.id})
	for _, size := range [][2]int{{120, 20}, {80, 20}, {40, 20}, {23, 20}, {22, 20}, {10, 20}, {3, 20}, {2, 20}, {1, 20}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for i, l := range m.pickerLines(size[0], m.listHeight()) {
			if w := ansi.StringWidth(l); w > size[0] || strings.Contains(l, "\n") {
				t.Errorf("%v: width %d: %q", size, w, l)
			}
			if size[0] >= 40 && i < 10 && !strings.Contains(l, "needle") {
				t.Errorf("%v: the match isn't visible: %q", size, l)
			}
			if size[0] >= 80 && i < 10 && i%2 == 0 && !strings.Contains(l, "blåbær.txt:1234") {
				t.Errorf("%v: the name isn't visible: %q", size, l)
			}
		}
	}
}

func TestTextSearchHighlightsTheMatch(t *testing.T) {
	old := renderer.ColorProfile()
	renderer.SetColorProfile(termenv.ANSI256)
	defer renderer.SetColorProfile(old)
	m, dir := newTestModel(t, 0)
	writeFile(t, dir, "a.txt", "one needle\ntwo needle")
	findText(t, m, "needle")
	lines := m.pickerLines(80, 5)
	if !strings.Contains(lines[0], selectedStyle.Underline(true).Render("needle")) || !strings.Contains(lines[1], matchStyle.Render("needle")) {
		t.Errorf("got %q", lines)
	}
}

func TestTextSearchStatus(t *testing.T) {
	limit := make([]pickMatch, textLimit)
	for _, c := range []struct {
		matches []pickMatch
		status  fs.SearchStatus
		width   int
		want    string
	}{
		{nil, fs.SearchStatus{}, 80, " 0/0 matches  searching… · 0 files searched"},
		{limit[:1], fs.SearchStatus{Done: true, Files: 1}, 80, " 1/1 match  1 file searched"},
		{limit, fs.SearchStatus{Done: true, Truncated: true, Files: 900, Large: 2}, 80,
			" 1/5000 matches  stopped at 5000, type more to narrow it down"},
		{limit[:9], fs.SearchStatus{Done: true, Truncated: true, Files: 200_000}, 80,
			" 1/9 matches  too many files, start deeper to search them all"},
		{limit[:9], fs.SearchStatus{Done: true, Files: 40, Large: 2, Online: 5, Ignored: true}, 80,
			" 1/9 matches  40 files searched · 2 large files skipped · 5 in iCloud skipped"},
		{limit[:9], fs.SearchStatus{Done: true, Files: 40, Large: 1, Online: 5, Ignored: true, Unreadable: 3, Capped: 1}, 200,
			" 1/9 matches  40 files searched · 1 large file skipped · 5 in iCloud skipped" +
				" · ignored files left out · 3 unreadable · more matches in 1 file"},
	} {
		p := picker{matches: c.matches, text: textSearch{searcher: &fakeSearch{}, status: c.status}}
		got := ansi.Strip(p.textStatus(c.width))
		if w := ansi.StringWidth(got); w > c.width || !strings.HasPrefix(got, c.want) {
			t.Errorf("got  %q (%d)\nwant %q", got, w, c.want)
		}
	}
}

func TestCapitalTIsTextInPrompts(t *testing.T) {
	m, _ := newTestModel(t, 1)
	for _, key := range []string{"/", "n", "f", "r", "F", "T"} {
		m.Update(keys(key))
		m.input.set("")
		mode := m.mode
		m.Update(keys("T"))
		if m.input.String() != "T" || m.mode != mode {
			t.Errorf("%s: input %q, mode %d", key, m.input.String(), m.mode)
		}
		press(m, tea.KeyEsc)
	}
	if help := helpContent(100, 100); !slices.ContainsFunc(help, func(l string) bool {
		return strings.Contains(ansi.Strip(l), "T             search text in files below")
	}) {
		t.Error("not in the help")
	}
}
