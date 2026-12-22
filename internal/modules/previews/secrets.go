// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package previews

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// secretNames are what the name of a query parameter that carries a
// credential or a single-use code contains (access_token, X-Amz-Signature,
// apikey, oauth_code): a preview's GET could sign someone in, confirm
// something or use the link up. A harmless name that contains one only
// costs a preview.
var secretNames = []string{
	"token", "auth", "key", "code", "otp", "password", "secret", "sig", "session", "ticket", "jwt",
}

// actionWords are what the address of a link that does something when it
// is opened contains, in lower case and without accents (folded): there
// words between hyphens may be a passphrase, so none passes as an
// article's title. A title that holds one only costs a preview.
var actionWords = []string{
	"confirm", "verif", "validat", "reset", "invit", "login", "log-in", "log_in", "signin", "sign-in", "sign_in", "signup", "sign-up", "sign_up",
	"subscribe", "opt-out", "optout", "activat", "magic", "accept", "approve", "join", "share", "register", "recover", "redeem",
	"password", "passcode", "token", "secret", "claim", "delete", "cancel", "unlock", "sso", "access",
	// German
	"einladung", "bestatig", "bestaetig", "abmeld", "anmeld", "passwort", "zurucksetz", "zuruecksetz", "freigabe", "einlos", "einloes",
	// Spanish; invit, confirm and cancel cover theirs
	"restablecer", "contrasena",
}

// articleFolders are the path segments under which a site keeps articles.
var articleFolders = []string{
	"blog", "news", "article", "articles", "artikel", "noticias", "wiki", "docs", "post", "posts", "story",
}

// articleDate is a date in a path: /2026/12/ or 2026-12-22.
var articleDate = regexp.MustCompile(`/(19|20)\d\d/(0?[1-9]|1[0-2])/|\b(19|20)\d\d-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])\b`)

// minSecretPart is the length from which a path segment or query value
// of letters and digits counts as a token rather than a word.
const minSecretPart = 20

// secretLink reports whether u looks like it carries a token: a query
// parameter named like one, or a path segment or query value that holds
// a long run of letters and digits with both in it, but for the title in
// the path of an article's address. Such a link gets no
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
	acts, article := action(u), articlePath(u.Path)
	for part := range strings.SplitSeq(u.Path, "/") {
		if holdsToken(part) && (acts || !slug(part) || !article && !namesYear(part)) {
			return true
		}
	}
	return false
}

// action reports whether u's host, path or query holds one of actionWords.
func action(u *url.URL) bool {
	query, err := url.QueryUnescape(u.RawQuery)
	if err != nil {
		return true // nobody can say what it asks for
	}
	place := folded(u.Host + u.Path + "?" + query)
	return slices.ContainsFunc(actionWords, func(word string) bool { return strings.Contains(place, word) })
}

// folded is s in lower case, its letters without accents.
func folded(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(strings.ToLower(s)))
}

// articlePath reports whether a path shows that it leads to an article: by
// a date, the ending of a page or a folder of articles. Words and a number
// alone are a passphrase as well.
func articlePath(path string) bool {
	path = strings.ToLower(path)
	return strings.HasSuffix(path, ".html") || strings.HasSuffix(path, ".htm") || articleDate.MatchString(path) ||
		slices.ContainsFunc(strings.Split(path, "/"), func(part string) bool { return slices.Contains(articleFolders, part) })
}

// namesYear reports whether a title holds a year from 1900 to 2099.
func namesYear(title string) bool {
	return slices.ContainsFunc(titleParts(title), func(p string) bool {
		return len(p) == 4 && digitsIn(p) == 4 && (p[:2] == "19" || p[:2] == "20")
	})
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

// Of a slug: the digits a short title may hold in all (a year, a
// version), those of a longer one (an article's id; a ten-digit code is
// more), the words that make it a longer one, more than a usual
// passphrase has, and the longest mix of letters and digits (v2, 26th).
const (
	maxVersion   = 4
	maxArticleID = 8
	minTitle     = 5
	maxMix       = 4
)

// slug reports whether s reads as words between separators, as an
// article's title in its address does (10-things-to-know-in-2026.html): at
// least two words, more of them than anything else, and no more digits
// than a title has. Parts that all have one length are the
// groups of a code, and a part of mixed case is a piece of base64.
func slug(s string) bool {
	parts := titleParts(s)
	words, digits := 0, 0
	for _, p := range parts {
		n := digitsIn(p)
		digits += n
		switch {
		case n == 0 && word(p):
			words++
		case n == 0 || n < len(p) && len(p) > maxMix:
			return false
		}
	}
	mixedLengths := slices.ContainsFunc(parts, func(p string) bool { return len(p) != len(parts[0]) })
	return mixedLengths && words >= 2 && 2*words >= len(parts) && (digits <= maxVersion || digits <= maxArticleID && words >= minTitle)
}

// titleParts are the words and numbers of a title in an address.
func titleParts(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '_' || r == '.' })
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
