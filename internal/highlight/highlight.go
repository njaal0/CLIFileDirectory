// Package highlight splits source code into kinds of tokens. Choosing colors
// is up to the caller.
package highlight

import (
	"context"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

type Kind int

const (
	Plain Kind = iota
	Comment
	Keyword
	String
	Number
	Name // functions, types, headings and similar
)

// Span is a piece of a line.
type Span struct {
	Kind Kind
	Text string
}

// Lines highlights lines based on the file's name. It returns nil if the
// language isn't known, ctx is cancelled, or anything goes wrong. Otherwise,
// the text of each line is exactly the same as the original.
func Lines(ctx context.Context, name string, lines []string) (out [][]Span) {
	// A bug in one of the many language definitions shouldn't crash the app.
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()

	lexer := lexers.Match(name)
	if lexer == nil {
		return nil
	}
	tokens, err := lexer.Tokenise(nil, strings.Join(lines, "\n"))
	if err != nil {
		return nil
	}

	out = [][]Span{nil}
	for token := tokens(); token != chroma.EOF; token = tokens() {
		if ctx.Err() != nil {
			return nil
		}
		kind := kindOf(token.Type)
		for i, text := range strings.Split(token.Value, "\n") {
			if i > 0 {
				out = append(out, nil)
			}
			if text != "" {
				last := len(out) - 1
				out[last] = append(out[last], Span{kind, text})
			}
		}
	}

	// Some languages add a line break at the end.
	if len(out) == len(lines)+1 && len(out[len(lines)]) == 0 {
		out = out[:len(lines)]
	}
	if len(out) != len(lines) {
		return nil
	}
	for i, spans := range out {
		rest := lines[i]
		for _, s := range spans {
			var ok bool
			if rest, ok = strings.CutPrefix(rest, s.Text); !ok {
				return nil
			}
		}
		if rest != "" {
			return nil
		}
	}
	return out
}

func kindOf(t chroma.TokenType) Kind {
	switch {
	case t.InCategory(chroma.Comment):
		return Comment
	case t.InCategory(chroma.Keyword), t == chroma.NameTag:
		return Keyword
	case t.InSubCategory(chroma.LiteralString):
		return String
	case t.InSubCategory(chroma.LiteralNumber):
		return Number
	case t == chroma.NameFunction, t == chroma.NameClass, t == chroma.NameAttribute,
		t == chroma.NameBuiltin, t == chroma.GenericHeading, t == chroma.GenericSubheading:
		return Name
	}
	return Plain
}
