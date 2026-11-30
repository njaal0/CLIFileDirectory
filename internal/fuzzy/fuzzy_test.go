package fuzzy

import (
	"fmt"
	"slices"
	"testing"
)

func TestMatch(t *testing.T) {
	for _, c := range []struct {
		query, target string
		want          []int // nil means no match
	}{
		{"view", "ui/View.go", []int{3, 4, 5, 6}},
		{"uvg", "ui/view.go", []int{0, 3, 8}},
		{"BLÅ", "æøå/blåbær", []int{4, 5, 6}},
		{"go ui", "ui/view.go", []int{8, 9, 0, 1}},
		{"ui/v", "ui/view.go", []int{0, 1, 2, 3}},
		{"zzz", "ui/view.go", nil},
		{"view zzz", "ui/view.go", nil},
		{"longer than it", "x", nil},
	} {
		_, got, ok := Parse(c.query).Match(Fold(c.target))
		if ok != (c.want != nil) || !slices.Equal(got, c.want) {
			t.Errorf("%q in %q: got %v (%v), want %v", c.query, c.target, got, ok, c.want)
		}
	}
	if _, _, ok := Parse(" ").Match(Fold("anything")); !ok {
		t.Error("an empty query should match everything")
	}
}

func TestRanking(t *testing.T) {
	// Each list goes from best to worst.
	for query, targets := range map[string][]string{
		"view": {"ui/view", "ui/view.go", "ui/preview.go", "view/main.go", "ui/v_i_e_w.go"},
		"main": {"cmd/main.go", "cmd/domain.go", "m/a/i/n"},
	} {
		prev := 1 << 30
		for _, target := range targets {
			score, _, ok := Parse(query).Match(Fold(target))
			if !ok || score >= prev {
				t.Errorf("%q: %q scored %d (match %v), previous one scored %d", query, target, score, ok, prev)
			}
			prev = score
		}
	}
}

func BenchmarkMatch50k(b *testing.B) {
	targets := make([][]rune, 50_000)
	for i := range targets {
		targets[i] = Fold(fmt.Sprintf("some/project/internal/package%d/component_%d.go", i%97, i))
	}
	p := Parse("pkgcomp")
	for b.Loop() {
		for _, target := range targets {
			p.Match(target)
		}
	}
}
