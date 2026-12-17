// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Truncate cuts s to at most n bytes of valid UTF-8.
func Truncate(s string, n int) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8Start(s[n]) {
		n--
	}
	return s[:n]
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// maxName is the longest name, in characters.
const maxName = 100

// NormalizeName returns a trimmed display or passkey name of 1 to 100
// characters, or ErrInvalidInput. A name with a character that hides or
// turns the text around it is refused (Unprintable): it shows wherever
// the name does. A name a provider or an import sends is cleaned instead
// (CleanName).
func NormalizeName(field, raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(name); n < 1 || n > maxName || Unprintable(name) {
		return "", fmt.Errorf("%w: %s must be one line of 1 to %d characters, without control or invisible characters", ErrInvalidInput, field, maxName)
	}
	return name, nil
}

// CleanName is a name an identity provider or an import sends, made one
// NormalizeName accepts (CleanText). When nothing visible remains it is
// fallback cleaned the same way (an address's local part, a group's
// previous name). A provider's name must never stop a change of what it
// manages, such as disabling the account.
func CleanName(raw, fallback string) (string, error) {
	name, err := NormalizeName("displayName", CleanText(raw, maxName))
	if err != nil {
		return NormalizeName("displayName", CleanText(fallback, maxName))
	}
	return name, nil
}

// CleanText is a one-line text a provider sends, such as a title, made one
// Unprintable accepts: line breaks and tabs become spaces, what Unprintable
// refuses is dropped, and it is cut to limit characters only then, so
// dropped characters never take the place of visible ones. It is empty
// when nothing visible remains.
func CleanText(raw string, limit int) string {
	runes := drop([]rune(oneLine(strings.ToValidUTF8(raw, ""))))
	runes = drop([]rune(oneLine(string(runes))))
	runes = drop(runes[:min(len(runes), limit)])
	text := oneLine(string(runes))
	if Unprintable(text) {
		return ""
	}
	return text
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// drop drops what Unprintable refuses until nothing more is; a dropped
// character can leave a joiner or selector without what it stands by.
func drop(runes []rune) []rune {
	for {
		kept := make([]rune, 0, len(runes))
		for i, r := range runes {
			if !refusedAt(runes, i) {
				kept = append(kept, r)
			}
		}
		if len(kept) == len(runes) {
			return kept
		}
		runes = kept
	}
}

// Unprintable reports whether s, valid UTF-8, holds a character that
// hides or turns the text around it: a control character or line
// separator, a format character such as a direction override or isolate,
// a zero-width space or a tag character (so the tag flags of England,
// Scotland and Wales too), a blank filler such as U+3164, a private-use,
// unassigned or noncharacter code point (hidden); or whether a text that
// is not empty shows nothing at all. What writing needs passes
// where it belongs: the zero-width non-joiner and joiner between two
// visible characters (Persian and Indic names, emoji sequences such as
// 👨‍💻), the joiner also after an emoji's U+FE0F (👩‍❤️‍👨), and one
// variation selector right after a visible character (❤️, keycaps).
func Unprintable(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	runes := []rune(s)
	seen := false
	for i, r := range runes {
		if refusedAt(runes, i) {
			return true
		}
		seen = seen || shown(r)
	}
	return s != "" && !seen
}

// The joiners, and the selector after which an emoji sequence may join.
const (
	zwnj  = '\u200c'
	zwj   = '\u200d'
	emoji = '\ufe0f'
)

// refusedAt reports whether the character at i is refused where it stands.
func refusedAt(runes []rune, i int) bool {
	r := runes[i]
	switch {
	case r == zwnj || r == zwj:
		return !joins(runes, i)
	case selector(r):
		return i == 0 || !shown(runes[i-1])
	}
	return hidden(r)
}

// joins reports whether the joiner at i stands between a visible character,
// a mark (an Indic virama) or an emoji's selector, and a visible character.
func joins(runes []rune, i int) bool {
	if i == 0 || i == len(runes)-1 || !shown(runes[i+1]) {
		return false
	}
	prev := runes[i-1]
	switch {
	case shown(prev), unicode.In(prev, unicode.M) && !selector(prev):
		return true
	case prev == emoji:
		return i >= 2 && shown(runes[i-2])
	}
	return false
}

// hidden is a character that hides or shows blank: any of Unicode's
// other category C (control, format, private use, surrogate, and
// unassigned, which includes the noncharacters: none a reader can see), a
// line or paragraph separator, a default-ignorable one (the Hangul
// fillers, U+034F, U+17B4), or the empty Braille pattern.
func hidden(r rune) bool {
	return unicode.In(r, unicode.C, unicode.Zl, unicode.Zp, unicode.Other_Default_Ignorable_Code_Point) || r == brailleBlank
}

// brailleBlank is the empty Braille pattern, a symbol that shows nothing.
const brailleBlank = '\u2800'

// selector is a variation selector: the emoji and text ones, the
// ideographic ones and Mongolian's free variation selectors.
func selector(r rune) bool { return unicode.Is(unicode.Variation_Selector, r) }

// shown is a character that shows on its own: a letter, number,
// punctuation or symbol that does not hide.
func shown(r rune) bool {
	return unicode.In(r, unicode.L, unicode.N, unicode.P, unicode.S) && !hidden(r)
}
