// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package trust

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Bounds of Named: the shortest text it takes from the person's words (a
// letter or two picked from them could spell out anything), and the most
// texts, names, lists and objects one input may hold, nested or not.
const (
	minNamed = 3
	maxNamed = 10
)

// Named says a call sends nothing but the person's own words (Words), so
// what others wrote in the conversation cannot have steered it (docs/explanation/trust-rules.md): every destination is known, and every text of its input, and
// every name of an object its schema does not declare, is a piece of
// what they wrote, byte for byte (only runs of white space count as one
// space), starting and ending on word boundaries, at least minNamed
// long. The whole input, however nested, holds at most maxNamed such
// texts and names, lists and objects below the input itself, each text
// once and no list or object empty. Case, punctuation, a choice among
// repeated pieces, the shape of empty or nested lists, an empty text, a
// number, a switch or null are no words of theirs: the model could have
// chosen them to carry what it read.
func Named(input, schema map[string]any, ds []runs.Destination, words []string) bool {
	if slices.ContainsFunc(ds, func(d runs.Destination) bool { return !d.Known }) {
		return false
	}
	n := namer{said: make([]string, len(words)), seen: map[string]bool{}}
	for i, w := range words {
		n.said[i] = spaced(w)
	}
	return n.object(input, schema)
}

// namer counts and remembers the parts of one input across all its
// levels, so neither nesting nor undeclared names escape the bound.
type namer struct {
	said  []string
	seen  map[string]bool
	parts int
}

func (n *namer) named(v any, schema map[string]any) bool {
	switch t := v.(type) {
	case string:
		return n.text(t)
	case map[string]any:
		return n.part(len(t)) && n.object(t, schema)
	case []any:
		if !n.part(len(t)) {
			return false
		}
		items, _ := schema["items"].(map[string]any)
		for _, child := range t {
			if !n.named(child, items) {
				return false
			}
		}
		return true
	}
	return false
}

// object takes the names and values of o.
func (n *namer) object(o, schema map[string]any) bool {
	props, _ := schema["properties"].(map[string]any)
	for key, child := range o {
		sub, declared := props[key].(map[string]any)
		if !declared && !n.text(key) || !n.named(child, sub) {
			return false
		}
	}
	return true
}

// part counts a list or an object of size elements: within the bound and
// not empty, as its shape alone could carry what the model read.
func (n *namer) part(size int) bool {
	n.parts++
	return size > 0 && n.parts <= maxNamed
}

// text takes one text or name: a new one, within the bound, that is a
// piece of the person's words.
func (n *namer) text(t string) bool {
	piece := spaced(t)
	n.parts++
	if n.parts > maxNamed || n.seen[piece] {
		return false
	}
	n.seen[piece] = true
	return utf8.RuneCountInString(piece) >= minNamed && slices.ContainsFunc(n.said, func(s string) bool { return within(s, piece) })
}

// spaced is s trimmed, each run of white space one space.
func spaced(s string) string { return strings.Join(strings.Fields(s), " ") }

// within says piece is in s on word boundaries: the text beside it does
// not go on with the word (joined).
func within(s, piece string) bool {
	for from := 0; ; {
		i := strings.Index(s[from:], piece)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(piece)
		if !joined(s[:start], "") && !joined("", s[end:]) {
			return true
		}
		from = start + 1
	}
}

// joined says the text beside a piece goes on with the piece's word: a
// letter, digit, combining mark or '_' next to it, or a '.' with one of
// those beyond it ("com" of "notevil.com", "27" of "1.27"), while a
// sentence's full stop ends a word. before is the text before the piece,
// after the text after it; one of them is passed.
func joined(before, after string) bool {
	next := func() (rune, int) {
		if before != "" {
			r, size := utf8.DecodeLastRuneInString(before)
			before = before[:len(before)-size]
			return r, size
		}
		r, size := utf8.DecodeRuneInString(after)
		after = after[size:]
		return r, size
	}
	r, size := next()
	if r == '.' {
		r, size = next()
	}
	return size > 0 && wordRune(r)
}

func wordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.In(r, unicode.Mn, unicode.Mc) || r == '_'
}
