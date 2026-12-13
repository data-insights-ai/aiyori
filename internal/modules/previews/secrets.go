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
// backticks (docs/adr/0017-shared-channels-and-link-previews.md).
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
// percent and similar encodings are left out.
func holdsToken(s string) bool {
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
