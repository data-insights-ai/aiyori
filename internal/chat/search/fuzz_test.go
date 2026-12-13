// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzMarkdownSnippet cuts arbitrary Markdown into a search hit's snippet.
// Its corpus is testdata/fuzz; go test -fuzz (make fuzz) explores further.
// No text or query panics it, and a snippet is valid UTF-8 text on one
// line wherever the text was, with every marked part a match.
func FuzzMarkdownSnippet(f *testing.F) {
	f.Fuzz(func(t *testing.T, markdown, query string) {
		words := strings.Fields(query)
		for _, p := range snippet(markdown, words) {
			if p.Text == "" || strings.ContainsAny(p.Text, "\n\r") {
				t.Fatalf("snippet(%q, %q) has the part %q", markdown, query, p.Text)
			}
			if utf8.ValidString(markdown) && !utf8.ValidString(p.Text) {
				t.Fatalf("snippet(%q, %q) cut a character: %q", markdown, query, p.Text)
			}
			if p.Match && !matches(p.Text, prefixes(words)) {
				t.Fatalf("snippet(%q, %q) marks %q", markdown, query, p.Text)
			}
		}
	})
}
