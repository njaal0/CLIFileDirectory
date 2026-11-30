// Package state remembers bookmarks and recently used folders between runs.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

const maxRecent = 200

// Visit is a folder the user has ended up in, and how often.
type Visit struct {
	Path  string    `json:"path"`
	Count int       `json:"count"`
	Last  time.Time `json:"last"`
}

// score combines how often and how recently a folder was used.
func (v Visit) score(now time.Time) float64 {
	weight := 0.25
	switch age := now.Sub(v.Last); {
	case age < time.Hour:
		weight = 4
	case age < 24*time.Hour:
		weight = 2
	case age < 7*24*time.Hour:
		weight = 0.5
	}
	return float64(v.Count) * weight
}

// Places is everything that is saved.
type Places struct {
	Bookmarks []string `json:"bookmarks"`
	Recent    []Visit  `json:"recent"`
}

func (p Places) IsBookmarked(path string) bool {
	return slices.Contains(p.Bookmarks, path)
}

// Ranked returns every saved folder once: bookmarks in the order they were
// added, then the rest with the most used and most recent first.
func (p Places) Ranked(now time.Time) []string {
	out := slices.Clone(p.Bookmarks)
	for _, v := range sortedVisits(p.Recent, now) {
		if !p.IsBookmarked(v.Path) {
			out = append(out, v.Path)
		}
	}
	return out
}

// Match returns the saved folders matching query, best first. It's used to
// jump without asking, so it is strict: every word must appear in the path,
// and the last one in the folder's own name.
func (p Places) Match(query string, now time.Time) []string {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return nil
	}
	last := words[len(words)-1]

	quality := map[string]int{}
	var out []string
	for _, path := range p.Ranked(now) {
		lower := strings.ToLower(path)
		name := filepath.Base(lower)
		if !strings.Contains(name, last) ||
			slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(lower, w) }) {
			continue
		}
		switch {
		case name == last:
			quality[path] = 2
		case strings.HasPrefix(name, last):
			quality[path] = 1
		}
		out = append(out, path)
	}
	sort.SliceStable(out, func(i, j int) bool { return quality[out[i]] > quality[out[j]] })
	return out
}

func sortedVisits(visits []Visit, now time.Time) []Visit {
	out := slices.Clone(visits)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].score(now), out[j].score(now)
		if a != b {
			return a > b
		}
		return out[i].Last.After(out[j].Last)
	})
	return out
}

// Store reads and writes Places as a JSON file. Every change starts from what
// is on disk, so navcd sessions in several terminals keep each other's changes.
type Store struct{ path string }

func NewStore(path string) *Store { return &Store{path: path} }

// DefaultStore uses the user's config directory. If there isn't one, the
// store's methods return an error and everything else keeps working.
func DefaultStore() *Store {
	dir, err := os.UserConfigDir()
	if err != nil {
		return NewStore("")
	}
	return NewStore(filepath.Join(dir, "navcd", "places.json"))
}

func (s *Store) Load() (Places, error) {
	var p Places
	if s.path == "" {
		return p, errors.New("can't find a folder to save places in")
	}
	data, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return p, nil
	} else if err != nil {
		return p, fmt.Errorf("can't read saved places: %w", err)
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return Places{}, fmt.Errorf("saved places are damaged, fix or delete %s: %w", s.path, err)
	}
	return p, nil
}

// RecordVisit notes that the user ended up in path.
func (s *Store) RecordVisit(path string, now time.Time) error {
	_, err := s.update(func(p *Places) {
		i := slices.IndexFunc(p.Recent, func(v Visit) bool { return v.Path == path })
		if i < 0 {
			p.Recent = append(p.Recent, Visit{Path: path})
			i = len(p.Recent) - 1
		}
		p.Recent[i].Count++
		p.Recent[i].Last = now
		if len(p.Recent) > maxRecent {
			p.Recent = sortedVisits(p.Recent, now)[:maxRecent]
		}
	})
	return err
}

// SetBookmark adds or removes a bookmark and returns the updated places.
func (s *Store) SetBookmark(path string, on bool) (Places, error) {
	return s.update(func(p *Places) {
		p.Bookmarks = without(p.Bookmarks, path)
		if on {
			p.Bookmarks = append(p.Bookmarks, path)
		}
	})
}

// Forget removes path from both bookmarks and recent folders. The folder
// itself isn't touched.
func (s *Store) Forget(path string) (Places, error) {
	return s.update(func(p *Places) {
		p.Bookmarks = without(p.Bookmarks, path)
		p.Recent = slices.DeleteFunc(p.Recent, func(v Visit) bool { return v.Path == path })
	})
}

func without(paths []string, path string) []string {
	return slices.DeleteFunc(paths, func(p string) bool { return p == path })
}

// update applies change to what's on disk. If the file can't be read it is
// left alone rather than replaced. The new version is written to a temporary
// file first, so a crash can't leave a half-written one behind.
func (s *Store) update(change func(*Places)) (Places, error) {
	p, err := s.Load()
	if err != nil {
		return p, err
	}
	change(&p)

	if err := s.write(p); err != nil {
		return p, fmt.Errorf("can't save places: %w", err)
	}
	return p, nil
}

func (s *Store) write(p Places) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "places-*.tmp") // only readable by the user
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // does nothing once renamed
	_, err = tmp.Write(append(data, '\n'))
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}
