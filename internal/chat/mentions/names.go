// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mentions

import (
	"regexp"
	"slices"
	"strings"
)

// atName is a mention as other chats write it (Mattermost, Slack): @ and
// a name of letters, digits, '.', '-', '_' or ':', beginning with a
// letter or digit.
var atName = regexp.MustCompile(`@([[:alnum:]][[:alnum:]._:\-]*)`)

// trailing is what may end a sentence after a name and is tried off it,
// as Mattermost does.
const trailing = ".-_:"

// FromNames writes each @name in text that resolve knows as its token,
// <@token> (an account id, "channel" or "here"), the way an import
// brings another chat's mentions over. A name counts as Parse reads a
// token: only in text (never in code, raw HTML or an image's alt text)
// and not after a backslash; and, as Mattermost reads it, not after a
// letter, digit or _ (an address is no mention), case as written. A
// name resolve does not know is tried without its trailing '.', '-', '_'
// and ':', which then stay after the token. Names it never knows stay as
// written and are returned, in order, each once.
func FromNames(text string, resolve func(name string) (token string, ok bool)) (string, []string) {
	type found struct {
		start, stop int
		token       string
	}
	var (
		tokens     []found
		unresolved []string
	)
	source := []byte(text)
	textSpans(source, func(start, stop int) {
		for _, loc := range atName.FindAllSubmatchIndex(source[start:stop], -1) {
			at := start + loc[0]
			if at > 0 && wordOrEscape(source[at-1]) {
				continue
			}
			name := string(source[start+loc[2] : start+loc[3]])
			if candidate, token, ok := resolveTrimmed(name, resolve); ok {
				tokens = append(tokens, found{at, at + 1 + len(candidate), token})
			} else if !slices.Contains(unresolved, name) {
				unresolved = append(unresolved, name)
			}
		}
	})
	var b strings.Builder
	last := 0
	for _, t := range tokens {
		b.WriteString(text[last:t.start])
		b.WriteString("<@" + t.token + ">")
		last = t.stop
	}
	b.WriteString(text[last:])
	return b.String(), unresolved
}

// wordOrEscape reports whether a byte before @ makes it no mention: a
// letter, digit or _ (an address), a byte of a non-ASCII letter, or a
// backslash.
func wordOrEscape(c byte) bool {
	return c == '_' || c == '\\' || c >= 0x80 || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// resolveTrimmed resolves a name, else the name without its trailing
// punctuation, one character at a time; it returns the part resolved.
func resolveTrimmed(name string, resolve func(string) (string, bool)) (string, string, bool) {
	for candidate := name; candidate != ""; candidate = candidate[:len(candidate)-1] {
		if token, ok := resolve(candidate); ok {
			return candidate, token, true
		}
		if !strings.ContainsRune(trailing, rune(candidate[len(candidate)-1])) {
			break
		}
	}
	return "", "", false
}
