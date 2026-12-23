// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// SnippetPart is a piece of a hit's snippet; Match marks a word the
// search found. The API hands the parts over as they are, so a client
// highlights them without parsing markup.
type SnippetPart struct {
	Text  string
	Match bool
}

// Around a hit's first match, at most this many characters of its text.
const (
	snippetLength = 200
	snippetBefore = 60
)

// shown is the text of a hit its snippet is cut from: the message's and
// its cards', which the search reads too.
func shown(v chat.MessageView) string {
	return strings.TrimSpace(v.Markdown + "\n" + rich.CardsText(v.Cards))
}

// token is a run of letters and digits in a text, in bytes.
type token struct{ start, end int }

func tokens(text string) []token {
	var out []token
	start := -1
	for i, r := range text {
		switch {
		case letterOrDigit(r) && start < 0:
			start = i
		case !letterOrDigit(r) && start >= 0:
			out = append(out, token{start, i})
			start = -1
		}
	}
	if start >= 0 {
		out = append(out, token{start, len(text)})
	}
	return out
}

// prefixes are the folded runs of letters and digits of the words, which
// a word of a text matches by starting with one of them.
func prefixes(words []string) []string {
	var out []string
	for _, w := range words {
		for _, t := range tokens(w) {
			out = append(out, fold(w[t.start:t.end]))
		}
	}
	return out
}

// minPrefix is the shortest query word that matches as a prefix; a
// shorter one matches whole words only, as the postgres store's query
// does, so one letter does not match half the text.
const minPrefix = 2

// startsWith reports whether a folded word of a text matches the folded
// query word p.
func startsWith(folded, p string) bool {
	if utf8.RuneCountInString(p) < minPrefix {
		return folded == p
	}
	return strings.HasPrefix(folded, p)
}

// Words are the folded runs of letters and digits of text, lower case and
// without accents, as the search matches them; the assistants' handbook
// (assistant/internal/handbook) ranks its sections by them.
func Words(text string) []string {
	toks := tokens(text)
	out := make([]string, len(toks))
	for i, t := range toks {
		out[i] = fold(text[t.start:t.end])
	}
	return out
}

// WordMatches reports whether a folded word of a text matches a folded
// query word as the search does: by starting with it.
func WordMatches(word, query string) bool { return startsWith(word, query) }

func matches(word string, prefixes []string) bool {
	folded := fold(word)
	return slices.ContainsFunc(prefixes, func(p string) bool { return startsWith(folded, p) })
}

// MatchCount counts the words of text that start with one of the folded
// words of the query, as the search's configuration (lower case and
// unaccent, postgres/migrations/00013_search.sql) does; 0 unless every
// query word is found. chattest's store searches with it.
func MatchCount(text string, words []string) int {
	count := 0
	toks := tokens(text)
	for _, p := range prefixes(words) {
		found := 0
		for _, t := range toks {
			if startsWith(fold(text[t.start:t.end]), p) {
				found++
			}
		}
		if found == 0 {
			return 0
		}
		count += found
	}
	return count
}

// Markdown that a snippet leaves out: a snippet is plain text, so a
// client shows it as it is and an agent reads words, not syntax.
var (
	mdLink   = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	mdLine   = regexp.MustCompile(`(?m)^[ \t]*(?:#{1,6}[ \t]+|>[ \t]?|[-*+][ \t]+|\d+[.)][ \t]+|\x60{3}.*$)`)
	mdInline = strings.NewReplacer("**", "", "__", "", "~~", "", "`", "")
	// A single * or _ around words: the marks go when they stand outside
	// the word, so snake_case and 2 * 3 stay as written.
	mdEmphasis = regexp.MustCompile(`\*([^\s*](?:[^*\n]*?[^\s*])?)\*|_([^\s_](?:[^_\n]*?[^\s_])?)_`)
)

// plainText drops the Markdown syntax around the words of a text.
func plainText(markdown string) string {
	text := mdInline.Replace(mdLine.ReplaceAllString(mdLink.ReplaceAllString(markdown, "$1"), ""))
	return dropEmphasis(text)
}

// dropEmphasis removes the marks of single emphasis whose outer sides
// touch no letter or digit.
func dropEmphasis(text string) string {
	var b strings.Builder
	at := 0
	for _, m := range mdEmphasis.FindAllStringIndex(text, -1) {
		if wordBefore(text, m[0]) || wordAfter(text, m[1]) {
			continue
		}
		b.WriteString(text[at:m[0]])
		b.WriteString(text[m[0]+1 : m[1]-1])
		at = m[1]
	}
	b.WriteString(text[at:])
	return b.String()
}

func wordBefore(text string, i int) bool {
	r, _ := utf8.DecodeLastRuneInString(text[:i])
	return i > 0 && letterOrDigit(r)
}

func wordAfter(text string, i int) bool {
	r, _ := utf8.DecodeRuneInString(text[i:])
	return i < len(text) && letterOrDigit(r)
}

// snippet cuts text, as plain text on one line, to the part around its
// first match and marks the matching words; without words it is the
// text's beginning.
func snippet(text string, words []string) []SnippetPart {
	text = strings.Join(strings.Fields(plainText(text)), " ")
	if text == "" {
		return []SnippetPart{}
	}
	ps := prefixes(words)
	toks := tokens(text)
	first := -1
	if len(ps) > 0 {
		first = slices.IndexFunc(toks, func(t token) bool { return matches(text[t.start:t.end], ps) })
	}
	start, end := window(text, toks, first)
	var parts []SnippetPart
	add := func(s string, match bool) {
		if s == "" {
			return
		}
		if n := len(parts); n > 0 && parts[n-1].Match == match {
			parts[n-1].Text += s
			return
		}
		parts = append(parts, SnippetPart{Text: s, Match: match})
	}
	if start > 0 {
		add("…", false)
	}
	at := start
	for _, t := range toks {
		if t.start < start || t.end > end || !matches(text[t.start:t.end], ps) {
			continue
		}
		add(text[at:t.start], false)
		add(text[t.start:t.end], true)
		at = t.end
	}
	add(text[at:end], false)
	if end < len(text) {
		add("…", false)
	}
	return parts
}

// countRunes counts the characters window reads; a test counts the bytes
// it is given, the window's work.
var countRunes = utf8.RuneCountInString

// window is the byte range of the snippet: from a word boundary a little
// before the first match (or the start) to a word boundary within
// snippetLength characters. It reads only as far as the snippet reaches.
func window(text string, toks []token, first int) (int, int) {
	start, from := 0, 0
	if first > 0 {
		start, from = toks[first].start, first
		runes := 0
		for i := first - 1; i >= 0; i-- {
			if runes += countRunes(text[toks[i].start:toks[i+1].start]); runes > snippetBefore {
				break
			}
			start, from = toks[i].start, i
		}
	}
	// Counted as it goes and stopped at the length, so a long text costs
	// no more than its snippet.
	end, runes := start, 0
	for _, t := range toks[from:] {
		if runes += countRunes(text[end:t.end]); runes > snippetLength {
			return start, end
		}
		end = t.end
	}
	if runes+countRunes(text[end:]) <= snippetLength {
		end = len(text)
	}
	return start, end
}

// special are the letters unaccent folds that do not decompose.
var special = strings.NewReplacer("ß", "ss", "æ", "ae", "œ", "oe", "ø", "o", "đ", "d", "ł", "l", "ı", "i")

// fold lowers case and drops accents, close to what unaccent does.
func fold(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r >= utf8.RuneSelf }) {
		return strings.ToLower(s)
	}
	s = special.Replace(strings.ToLower(s))
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
