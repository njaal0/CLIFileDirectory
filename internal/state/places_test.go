package state

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

var now = time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)

func newStore(t *testing.T) *Store {
	return NewStore(filepath.Join(t.TempDir(), "navcd", "places.json"))
}

func TestPlacesSurviveAndMergeAcrossSessions(t *testing.T) {
	a := newStore(t)
	b := NewStore(a.path) // another terminal
	if _, err := a.SetBookmark("/a", true); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SetBookmark("/b", true); err != nil {
		t.Fatal(err)
	}
	if err := a.RecordVisit("/c", now); err != nil {
		t.Fatal(err)
	}
	p, err := NewStore(a.path).Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Ranked(now); !slices.Equal(got, []string{"/a", "/b", "/c"}) {
		t.Errorf("got %v", got)
	}
	if info, _ := os.Stat(a.path); info.Mode().Perm() != 0600 {
		t.Errorf("permissions = %v, want 0600", info.Mode().Perm())
	}
	if files, _ := os.ReadDir(filepath.Dir(a.path)); len(files) != 1 {
		t.Errorf("temporary files left behind: %v", files)
	}
}

func TestBookmarkAndForget(t *testing.T) {
	s := newStore(t)
	s.RecordVisit("/a", now)
	s.SetBookmark("/a", true)
	p, _ := s.SetBookmark("/a", true)
	if len(p.Bookmarks) != 1 || len(p.Ranked(now)) != 1 {
		t.Errorf("folder listed twice: %+v", p)
	}
	if p, _ = s.SetBookmark("/a", false); p.IsBookmarked("/a") || len(p.Recent) != 1 {
		t.Errorf("removing a bookmark should keep the visit: %+v", p)
	}
	s.SetBookmark("/a", true)
	if p, _ = s.Forget("/a"); len(p.Ranked(now)) != 0 {
		t.Errorf("not forgotten: %+v", p)
	}
}

func TestDamagedFileIsNeverOverwritten(t *testing.T) {
	s := newStore(t)
	os.MkdirAll(filepath.Dir(s.path), 0700)
	os.WriteFile(s.path, []byte("{oops"), 0600)
	_, bookmarkErr := s.SetBookmark("/a", true)
	if bookmarkErr == nil || s.RecordVisit("/a", now) == nil {
		t.Error("expected errors")
	}
	if got, _ := os.ReadFile(s.path); string(got) != "{oops" {
		t.Errorf("file was changed to %q", got)
	}
}

func TestRankingPrefersFrequentAndRecent(t *testing.T) {
	p := Places{Recent: []Visit{
		{"/old-favourite", 10, now.Add(-30 * 24 * time.Hour)}, // 2.5
		{"/once-now", 1, now},                        // 4
		{"/often-today", 5, now.Add(-2 * time.Hour)}, // 10
	}}
	want := []string{"/often-today", "/once-now", "/old-favourite"}
	if got := p.Ranked(now); !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
}

func TestRecentListIsCappedAndKeepsNewest(t *testing.T) {
	s := newStore(t)
	for i := 0; i < maxRecent+5; i++ {
		if err := s.RecordVisit(fmt.Sprintf("/%d", i), now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	p, _ := s.Load()
	if len(p.Recent) != maxRecent || p.Ranked(now)[0] != fmt.Sprintf("/%d", maxRecent+4) {
		t.Errorf("%d visits, first %s", len(p.Recent), p.Ranked(now)[0])
	}
}

func TestMatch(t *testing.T) {
	p := Places{
		Bookmarks: []string{"/work/my-project", "/work/projects"},
		Recent:    []Visit{{"/home/proj", 1, now}, {"/proj/docs", 9, now}, {"/p/r/o/j", 9, now}},
	}
	for query, want := range map[string][]string{
		// Exact name, then prefix, then anywhere. Never just a parent folder,
		// and never scattered letters.
		"proj":      {"/home/proj", "/work/projects", "/work/my-project"},
		"PROJ docs": {"/proj/docs"},
		"work proj": {"/work/projects", "/work/my-project"},
		"nothing":   nil,
		"  ":        nil,
	} {
		if got := p.Match(query, now); !slices.Equal(got, want) {
			t.Errorf("%q: got %v, want %v", query, got, want)
		}
	}
}

func TestSettings(t *testing.T) {
	s := newStore(t)
	if got, err := s.LoadSettings(); err != nil || got != (Settings{}) {
		t.Errorf("without a file: %+v, %v", got, err)
	}
	s.UpdateSettings(func(x *Settings) { x.Sort = "size" })
	s.UpdateSettings(func(x *Settings) { x.ShowHidden = true })
	if got, _ := s.LoadSettings(); got != (Settings{ShowHidden: true, Sort: "size"}) {
		t.Errorf("got %+v", got)
	}

	// Files from before a setting was added still work.
	os.WriteFile(s.settingsPath(), []byte(`{"show_hidden": true, "sort": "size"}`), 0600)
	if got, err := s.LoadSettings(); err != nil || got != (Settings{ShowHidden: true, Sort: "size"}) {
		t.Errorf("old file: %+v, %v", got, err)
	}
	s.UpdateSettings(func(x *Settings) { x.SortReversed = true })
	if got, _ := s.LoadSettings(); got != (Settings{ShowHidden: true, Sort: "size", SortReversed: true}) {
		t.Errorf("got %+v", got)
	}

	os.WriteFile(s.settingsPath(), []byte("{oops"), 0600)
	if s.UpdateSettings(func(x *Settings) { x.Sort = "name" }) == nil {
		t.Error("expected an error for a damaged file")
	}
	if got, _ := os.ReadFile(s.settingsPath()); string(got) != "{oops" {
		t.Errorf("damaged file was changed to %q", got)
	}
	if _, err := s.SetBookmark("/a", true); err != nil {
		t.Errorf("damaged settings shouldn't affect bookmarks: %v", err)
	}
}

// Macs can store å as an a followed by a ring.
func TestMatchDecomposedNames(t *testing.T) {
	path := "/home/Bla\u030aba\u0308r"
	p := Places{Bookmarks: []string{path}}
	for _, query := range []string{"blå", "bla\u030a"} {
		if got := p.Match(query, now); !slices.Equal(got, []string{path}) {
			t.Errorf("%q: got %v", query, got)
		}
	}
}
