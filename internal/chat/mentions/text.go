// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mentions

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// asciiPunctuation is what CommonMark lets a backslash escape.
const asciiPunctuation = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"

// Literal escapes every ASCII punctuation character of text with a
// backslash, which CommonMark allows for each: the text reads as written,
// with no link, image, heading, list, emphasis, code or HTML, and mentions
// nobody, no group and not the channel, so it notifies nobody.
// Integrations post text from outside with it, such as a meeting's
// transcript; it is at most twice as long.
func Literal(text string) string {
	var b strings.Builder
	b.Grow(len(text) + len(text)/4)
	for _, r := range text {
		if r < 0x80 && strings.ContainsRune(asciiPunctuation, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// countedIn is the offsets of the tokens that count in text before end.
func countedIn(text string, end int) []int {
	var at []int
	countedTokens([]byte(text), func(offset int, _ string) {
		if offset < end {
			at = append(at, offset)
		}
	})
	return at
}

// escapeAt puts a backslash before the bytes at the offsets, in order.
func escapeAt(text string, at []int) string {
	var b strings.Builder
	last := 0
	for _, i := range at {
		b.WriteString(text[last:i])
		b.WriteByte('\\')
		last = i
	}
	b.WriteString(text[last:])
	return b.String()
}

// ShortText is raw trimmed, when it is minLen to maxLen characters of
// valid UTF-8 without control characters: a name or description an
// outside tool or an admin gives. The error names the rule, for the
// caller's field.
func ShortText(raw string, minLen, maxLen int) (string, error) {
	text := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(text); n < minLen || n > maxLen || !utf8.ValidString(text) {
		return "", fmt.Errorf("%d to %d characters", minLen, maxLen)
	}
	if strings.ContainsFunc(text, unicode.IsControl) {
		return "", errors.New("no control characters")
	}
	return text, nil
}

// Settled is text when what an answer keeps of it (chat.AnswerText)
// mentions only what is allowed; else that text made literal (Literal),
// which mentions nobody however it is cut. Trimming and cutting can end a
// code block or span, so a writer checks the mentions of the text chat
// keeps, not of the one it wrote.
func Settled(text string, allowed func(Set) bool) string {
	if allowed(Parse(chat.AnswerText(text))) {
		return text
	}
	return chat.AnswerText(Literal(text))
}
