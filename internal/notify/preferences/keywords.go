// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package preferences

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxScanned is how much of a message's text keywords are looked for in,
// in bytes: a keyword in the first 16 KiB notifies, one further on does
// not. It bounds the work per message whatever its length.
const MaxScanned = 16 << 10

// Words lowers the first MaxScanned bytes of text and joins its words
// (runs of letters and digits) with single spaces; starts and ends are
// each word's offsets in that string, so a run of words is a substring.
func Words(text string) (norm string, starts, ends []int) {
	text = scanned(text)
	var b strings.Builder
	b.Grow(len(text))
	inWord := false
	for _, r := range text {
		if !wordRune(r) {
			if inWord {
				ends = append(ends, b.Len())
				inWord = false
			}
			continue
		}
		if !inWord {
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			starts = append(starts, b.Len())
			inWord = true
		}
		b.WriteRune(unicode.ToLower(r))
	}
	if inWord {
		ends = append(ends, b.Len())
	}
	return b.String(), starts, ends
}

// scanned cuts text to MaxScanned bytes on a character boundary.
func scanned(text string) string {
	if len(text) <= MaxScanned {
		return text
	}
	n := MaxScanned
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n]
}

// KeywordForm is how a keyword is kept and matched: its words, lowered
// and joined by single spaces; "" when it has no letter or digit.
func KeywordForm(k string) string {
	norm, _, _ := Words(k)
	return norm
}

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
