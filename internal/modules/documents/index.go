// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

const (
	// maxWord cuts a word of the index, and maxWords bounds all of a
	// document's with their places, in bytes: PostgreSQL refuses an index
	// over a mebibyte. A document past it is found by its other words.
	maxWord  = 64
	maxWords = 1_000_000
	// maxTimes is how often a word counts for the rank.
	maxTimes = 8
	// maxPiece cuts a long block, in characters, so a hit's text stays
	// small; its pieces keep the block's place.
	maxPiece = 8000
	// TitlePlace is the place of the title among a document's pieces.
	TitlePlace = -1
)

// Index is what the search keeps of a document: its pieces, the title first,
// and how often each folded word stands in it. The search finds and shows a
// document by it and reads no tree.
type Index struct {
	Words  map[string]int
	Pieces []Piece
}

// Piece is the title or a block of text, or a part of a long one. Place
// is the block's place among the blocks, from 0. Folded are its words, each
// between spaces, for Pattern.
type Piece struct {
	Place        int
	Text, Folded string
}

// indexOf is the index of a document of this title and these blocks; empty
// blocks count for the place alone.
func indexOf(title string, blocks []string) Index {
	x := Index{Words: map[string]int{}}
	size := 0
	add := func(place int, text string) {
		// PostgreSQL's text holds no NUL; the engine takes none any more.
		text = strings.ReplaceAll(text, "\x00", " ")
		words := cut(search.Words(text))
		for _, w := range words {
			n := x.Words[w]
			if n >= maxTimes {
				continue
			}
			more := 2
			if n == 0 {
				more += len(w) + 4
			}
			if size+more <= maxWords {
				size += more
				x.Words[w]++
			}
		}
		x.Pieces = append(x.Pieces, Piece{place, text, " " + strings.Join(words, " ") + " "})
	}
	add(TitlePlace, title)
	for place, text := range blocks {
		for _, piece := range pieces(strings.TrimSpace(text)) {
			add(place, piece)
		}
	}
	return x
}

// pieces cuts text to maxPiece characters each, at a space where there is one.
func pieces(text string) []string {
	var out []string
	for text != "" {
		end := len(text)
		if len(text) > maxPiece {
			n := 0
			for i := range text {
				if n == maxPiece {
					end = i
					break
				}
				n++
			}
		}
		if end < len(text) {
			if space := strings.LastIndexByte(text[:end], ' '); space > 0 {
				end = space
			}
		}
		out = append(out, text[:end])
		text = strings.TrimSpace(text[end:])
	}
	return out
}

func cut(words []string) []string {
	for i, w := range words {
		if r := []rune(w); len(r) > maxWord {
			words[i] = string(r[:maxWord])
		}
	}
	return words
}

// phrases are the words of a query as the index has them: each a phrase of
// folded words, mostly of one.
func phrases(words []string) [][]string {
	var out [][]string
	for _, w := range words {
		if p := cut(search.Words(w)); len(p) > 0 {
			out = append(out, p)
		}
	}
	return out
}

// Pattern is the regular expression, for Go and PostgreSQL alike, that finds
// a phrase in Piece.Folded: its words in their order, each by its start, one
// of a single letter whole. Folded words are letters and digits, so none is
// syntax.
func Pattern(phrase []string) string {
	var b strings.Builder
	for _, w := range phrase {
		b.WriteString(" " + w)
		if utf8.RuneCountInString(w) > 1 {
			b.WriteString("[^ ]*")
		}
	}
	return b.String() + " "
}

// Match is what of a document has the words: how many of the phrases it
// has anywhere, and the piece with the most of them, a block before the
// title and the first before others. When that is the title, Text is the
// document's beginning.
type Match struct {
	Found, Place int
	Text         string
}

// Match finds the phrases of f, false when the document lacks them. It is
// the rule the store's query keeps.
func (x Index) Match(f Found) (Match, bool) {
	patterns := make([]*regexp.Regexp, len(f.Phrases))
	for i, p := range f.Phrases {
		patterns[i] = regexp.MustCompile(Pattern(p))
	}
	anywhere := make([]bool, len(patterns))
	m, most := Match{Place: TitlePlace}, 0
	for _, piece := range x.Pieces {
		n := 0
		for i, p := range patterns {
			if p.MatchString(piece.Folded) {
				anywhere[i] = true
				n++
			}
		}
		if n > most || n > 0 && n == most && m.Place == TitlePlace {
			most, m.Place, m.Text = n, piece.Place, piece.Text
		}
	}
	for _, found := range anywhere {
		if found {
			m.Found++
		}
	}
	if m.Place == TitlePlace {
		m.Text = ""
		if len(x.Pieces) > 1 {
			m.Text = x.Pieces[1].Text
		}
	}
	return m, m.Found > 0 && (f.Any || !slices.Contains(anywhere, false))
}
