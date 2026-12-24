// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search

import (
	"strings"
	"unicode/utf8"
)

// MatchCount counts the words of text that start with one of the folded
// words of the query, as the search's configuration (lower case and
// unaccent, "chat.search") does; 0 unless every query word is found.
// chattest's store searches with it.
func MatchCount(text string, words []string) int {
	count := 0
	for _, n := range Matches(text, words) {
		if n == 0 {
			return 0
		}
		count += n
	}
	return count
}

// Matches counts for each word of a query where text matches it, as the
// search does: ignoring case and accents, a word by the start of one of the
// text's, a phrase by the words in its order.
func Matches(text string, words []string) []int {
	in := Words(text)
	out := make([]int, len(words))
	for i, w := range words {
		phrase := Words(w)
		if len(phrase) == 0 {
			continue
		}
		for at := range max(0, len(in)-len(phrase)+1) {
			if startsAll(in[at:], phrase) {
				out[i]++
			}
		}
	}
	return out
}

// startsAll reports whether in starts with the words of phrase, each by its
// start.
func startsAll(in, phrase []string) bool {
	for i, p := range phrase {
		if !startsWith(in[i], p) {
			return false
		}
	}
	return true
}

// TSQuery joins the words of a search as PostgreSQL's to_tsquery reads
// them, with AND or, for anyOf, with OR: each quoted and, from two letters
// on, as a prefix. Quoting hands every word to the parser of the
// configuration as a whole, so a word or a phrase is split into lexemes
// exactly as the text was ("e-mail", "example.org", "release plan" as a
// phrase), and no input is syntax.
func TSQuery(words []string, anyOf bool) string {
	terms := make([]string, len(words))
	for i, w := range words {
		terms[i] = "'" + strings.ReplaceAll(strings.ReplaceAll(w, `\`, `\\`), "'", "''") + "'"
		if utf8.RuneCountInString(w) >= minPrefix {
			terms[i] += ":*"
		}
	}
	if anyOf {
		return strings.Join(terms, " | ")
	}
	return strings.Join(terms, " & ")
}
