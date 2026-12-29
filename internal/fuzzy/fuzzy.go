// Package fuzzy ranks paths against a loosely typed query.
package fuzzy

import (
	"strings"
	"unicode"

	"github.com/njaal0/CLIFileDirectory/internal/paths"
)

// Fold lowercases s rune by rune, so positions in the result line up with
// []rune(s). Match expects its target in this form, made from text that has
// been through paths.Compose.
func Fold(s string) []rune {
	r := []rune(s)
	for i := range r {
		r[i] = unicode.ToLower(r[i])
	}
	return r
}

// Pattern is a parsed query: words that must all match, in any order.
type Pattern [][]rune

func Parse(query string) Pattern {
	var p Pattern
	for _, word := range strings.Fields(paths.Compose(query)) {
		p = append(p, Fold(word))
	}
	return p
}

// Every unbroken match outranks every scattered one.
const (
	unbrokenScore  = 100
	scatteredLimit = 90
)

// Match reports whether every word matches target (see Fold). It also returns
// a score, where higher is better, and the matching rune positions. Positions
// can repeat when words overlap.
func (p Pattern) Match(target []rune) (score int, positions []int, ok bool) {
	base := 0 // where the last path element starts
	for i, r := range target {
		if r == '/' || r == '\\' {
			base = i + 1
		}
	}
	for _, word := range p {
		s, pos := unbroken(word, target, base)
		if pos == nil {
			s, pos = scattered(word, target, base)
		}
		if pos == nil {
			return 0, nil, false
		}
		score += s
		positions = append(positions, pos...)
	}
	return score, positions, true
}

// unbroken finds the best place where word appears as a whole.
func unbroken(word, target []rune, base int) (int, []int) {
	best, at := 0, -1
	for i := 0; i+len(word) <= len(target); i++ {
		if !hasPrefix(target[i:], word) {
			continue
		}
		s := unbrokenScore
		if startsWord(target, i) {
			s += 30
		}
		if i >= base {
			s += 40
		}
		if i == base {
			s += 20
			if len(word) == len(target)-base {
				s += 30
			}
		}
		if s > best {
			best, at = s, i
		}
	}
	if at < 0 {
		return 0, nil
	}
	pos := make([]int, len(word))
	for i := range pos {
		pos[i] = at + i
	}
	return best, pos
}

// scattered matches word's letters in order with gaps between them, within
// the last path element if possible.
func scattered(word, target []rune, base int) (int, []int) {
	score := 0
	pos := subsequence(word, target, base)
	if pos != nil {
		score = 20
	} else if pos = subsequence(word, target, 0); pos == nil {
		return 0, nil
	}
	for i, at := range pos {
		if startsWord(target, at) {
			score += 8
		}
		if i > 0 {
			if gap := at - pos[i-1] - 1; gap == 0 {
				score += 5
			} else {
				score -= min(gap, 5)
			}
		}
	}
	return min(score, scatteredLimit), pos
}

// subsequence finds word's letters in order in target[from:]. It finds the
// earliest end, then walks back from there to keep the letters close together.
func subsequence(word, target []rune, from int) []int {
	w, end := 0, from
	for ; end < len(target) && w < len(word); end++ {
		if target[end] == word[w] {
			w++
		}
	}
	if w < len(word) {
		return nil
	}
	pos := make([]int, len(word))
	for i := end - 1; w > 0; i-- {
		if target[i] == word[w-1] {
			w--
			pos[w] = i
		}
	}
	return pos
}

func hasPrefix(s, prefix []rune) bool {
	for i, r := range prefix {
		if s[i] != r {
			return false
		}
	}
	return true
}

func startsWord(target []rune, i int) bool {
	return i == 0 || !unicode.IsLetter(target[i-1]) && !unicode.IsDigit(target[i-1])
}
