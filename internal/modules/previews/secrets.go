// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package previews

import (
	"net/url"
	"slices"
	"strings"
)

// secretNames are what the name of a query parameter that carries a
// credential or a single-use code contains (access_token, X-Amz-Signature,
// apikey, oauth_code): a preview's GET could sign someone in, confirm
// something or use the link up. A harmless name that contains one only
// costs a preview.
var secretNames = []string{
	"token", "auth", "key", "code", "otp", "password", "secret", "sig", "session", "ticket", "jwt",
}

// minSecretPart is the length from which a path segment or query value
// of letters and digits counts as a token rather than a word.
const minSecretPart = 20

// secretLink reports whether u looks like it carries a token: a query
// parameter named like one, or a path segment or query value that holds
// a long run of letters and digits with both in it. Such a link gets no
// preview; to keep any link from being fetched, its author writes it in
// backticks (docs/explanation/shared-channels.md).
func secretLink(u *url.URL) bool {
	for name, values := range u.Query() {
		lower := strings.ToLower(name)
		if slices.ContainsFunc(secretNames, func(secret string) bool { return strings.Contains(lower, secret) }) ||
			slices.ContainsFunc(values, holdsToken) {
			return true
		}
	}
	for part := range strings.SplitSeq(u.Path, "/") {
		if holdsToken(part) {
			return true
		}
	}
	return false
}

// holdsToken reports whether s, or one of its dot-separated parts (a
// JWT's), is token-like once the padding and separators of base64,
// percent and similar encodings are left out. An article's slug is none.
func holdsToken(s string) bool {
	if slug(s) {
		return false
	}
	if tokenLike(withoutSeparators(s)) {
		return true
	}
	for part := range strings.SplitSeq(s, ".") {
		if tokenLike(withoutSeparators(part)) {
			return true
		}
	}
	return false
}

// Of a slug: the longest number that is a year or a version, the longest
// one at all (an article's id), the longest mix of letters and digits
// (v2, mp3, 26th), and the words from which a title may carry an id.
const (
	maxVersion   = 4
	maxArticleID = 10
	maxMix       = 4
	minTitle     = 4
)

// slug reports whether s reads as words between separators, as an
// article's title in its address does (10-things-to-know-in-2026.html): at
// least two words, more of them than anything else, and numbers and mixes
// no longer than those of a title. Parts that all have one length are the
// groups of a code, and a part of mixed case is a piece of base64.
func slug(s string) bool {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '_' || r == '.' })
	words, number := 0, 0
	for _, p := range parts {
		switch digits := digitsIn(p); {
		case digits == 0 && word(p):
			words++
		case digits == len(p) && digits <= maxArticleID:
			number = max(number, digits)
		case digits == 0 || digits == len(p) || len(p) > maxMix:
			return false
		}
	}
	mixedLengths := slices.ContainsFunc(parts, func(p string) bool { return len(p) != len(parts[0]) })
	return mixedLengths && words >= 2 && 2*words >= len(parts) && (number <= maxVersion || words >= minTitle)
}

// digitsIn is how many digits s has.
func digitsIn(s string) int {
	return len(s) - len(strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return -1
		}
		return r
	}, s))
}

// word reports whether s is lower case after its first letter.
func word(s string) bool {
	return strings.IndexFunc(s[1:], func(r rune) bool { return r < 'a' || r > 'z' }) < 0
}

// withoutSeparators leaves out '=', '+', '.', '~', ':' and '%'.
func withoutSeparators(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune("=+.~:%", r) {
			return -1
		}
		return r
	}, s)
}

// tokenLike reports whether s is a run of at least minSecretPart letters,
// digits, '-' and '_' with both letters and digits.
func tokenLike(s string) bool {
	if len(s) < minSecretPart {
		return false
	}
	letters, digits := false, false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
			letters = true
		case r >= '0' && r <= '9':
			digits = true
		case r == '-' || r == '_':
		default:
			return false
		}
	}
	return letters && digits
}
