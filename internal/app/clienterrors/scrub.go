// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package clienterrors

import (
	"net/url"
	"regexp"
	"strings"
)

// The longest each scrubbed field is kept.
const (
	maxName    = 100
	maxMessage = 500
	maxToken   = 128
	maxFrames  = 12
	maxFrame   = 300
)

// What a report's text may carry that is not the code's: quoted text (a
// JSON.parse error quotes its input), addresses, URLs and paths with
// identifiers, queries and fragments, identifiers (base64 runs too) and
// long numbers. The code's own words, property names in single quotes, a
// frame's function, file, line and column stay: Firefox and Safari write a
// frame as fn@https://host/x.js:1:2, so the URLs go before the addresses,
// whose domain must have a dot before any colon or slash.
var (
	quoted     = regexp.MustCompile("\"[^\"]*\"|`[^`]*`|“[^”]*”")
	singles    = regexp.MustCompile(`'[^']*'`)
	identifier = regexp.MustCompile(`^'[A-Za-z_$][\w$.]{0,40}'$`)
	lineColumn = regexp.MustCompile(`(:\d+){1,2}$`)
	links      = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^\s()'"<>]+`)
	paths      = regexp.MustCompile(`(^|[\s(@])(/[^\s()'"<>]*)`)
	emails     = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}\b`)
	base64     = regexp.MustCompile(`[A-Za-z0-9+_-]{16,}={0,2}`)
	// words is a long name of the code (addEventListener,
	// react_stack_bottom_frame, runWithFiberInDEV): words of at least one
	// lowercase letter each, joined by a capital, - or _, perhaps ending in
	// an acronym. A random base64 run almost never reads so.
	words      = regexp.MustCompile(`^(?:[a-z]+|[A-Z][a-z]+)(?:[A-Z][a-z]+|[-_][a-z]+)*(?:[A-Z]{2,5})?$`)
	uuids      = regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	tokens     = regexp.MustCompile(`[A-Za-z0-9_-]*[0-9][A-Za-z0-9_-]*`)
	tokenChars = regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`)
	filename   = regexp.MustCompile(`^[\w.-]+\.(js|mjs|css|html|json|webmanifest|wasm)$`)
)

// Text is s without quoted text, addresses, identifiers and long numbers,
// URLs and paths scrubbed as URL does, cut to max characters.
func Text(s string, maxLen int) string {
	s = links.ReplaceAllStringFunc(s, frameURL)
	s = paths.ReplaceAllStringFunc(s, func(m string) string {
		lead := paths.FindStringSubmatch(m)[1]
		return lead + frameURL(strings.TrimPrefix(m, lead))
	})
	s = emails.ReplaceAllString(s, "<email>")
	s = quoted.ReplaceAllString(s, `"…"`)
	s = singles.ReplaceAllStringFunc(s, func(q string) string {
		if identifier.MatchString(q) {
			return q
		}
		return "'…'"
	})
	s = uuids.ReplaceAllString(s, "<id>")
	s = identifiers(s)
	s = numbers(s)
	return cut(s, maxLen)
}

// frameURL is a URL in a text scrubbed as URL does, a frame's line and column
// after it kept.
func frameURL(u string) string {
	position := lineColumn.FindString(u)
	return URL(strings.TrimSuffix(u, position)) + position
}

// identifiers replaces a base64 run of 16 characters or more, digits or
// not, unless it reads as words of the code or names a build file.
func identifiers(s string) string {
	var b strings.Builder
	last := 0
	for _, m := range base64.FindAllStringIndex(s, -1) {
		if words.MatchString(s[m[0]:m[1]]) || isAssetName(s, m) {
			continue
		}
		b.WriteString(s[last:m[0]])
		b.WriteString("<id>")
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// numbers replaces a run of letters and digits that holds a digit and is
// longer than a line or column number (an identifier, a phone number, a
// token) unless it follows a colon, as a frame's line and column do.
func numbers(s string) string {
	var b strings.Builder
	last := 0
	for _, m := range tokens.FindAllStringIndex(s, -1) {
		token := s[m[0]:m[1]]
		afterColon := m[0] > 0 && s[m[0]-1] == ':'
		if len(token) < 6 || afterColon || isAssetName(s, m) {
			continue
		}
		b.WriteString(s[last:m[0]])
		b.WriteString("<n>")
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// isAssetName reports whether the token at m is part of a build file's
// name (index-B4xYz12a.js), whose hash names the release, not a person.
func isAssetName(s string, m []int) bool {
	end := m[1]
	for end < len(s) && (s[end] == '.' || s[end] >= 'a' && s[end] <= 'z') {
		end++
	}
	start := m[0]
	for start > 0 && strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_-.", rune(s[start-1])) {
		start--
	}
	return filename.MatchString(s[start:end])
}

// Stack is a stack trace scrubbed line by line as Text, its first
// maxFrames lines.
func Stack(s string) string {
	lines := strings.Split(s, "\n")
	if len(lines) > maxFrames {
		lines = lines[:maxFrames]
	}
	for i, line := range lines {
		lines[i] = Text(strings.TrimSpace(line), maxFrame)
	}
	return strings.Join(lines, "\n")
}

// URL is u's scheme, host and path, the path's identifiers replaced by
// {id}; its user, query and fragment (an invitation's secret) are
// dropped. A path alone stays a path; what is no URL is dropped.
func URL(u string) string {
	parsed, err := url.Parse(strings.TrimSpace(u))
	if err != nil {
		return ""
	}
	segments := strings.Split(parsed.EscapedPath(), "/")
	for i, segment := range segments {
		segments[i] = pathSegment(segment)
	}
	path := strings.Join(segments, "/")
	if parsed.Host == "" {
		return cut(path, maxFrame)
	}
	return cut(parsed.Scheme+"://"+parsed.Host+path, maxFrame)
}

// pathSegment is a segment of a path, or {id} for an identifier: a UUID,
// a long name or one with several digits; a build file keeps its name.
func pathSegment(segment string) string {
	switch {
	case filename.MatchString(segment) && len(segment) <= 80:
		return segment
	case uuids.MatchString(segment), len(segment) > 40, strings.Contains(segment, "%"), strings.Contains(segment, "@"),
		len(segment) >= 6 && strings.ContainsAny(segment, "0123456789"):
		return "{id}"
	}
	return segment
}

// Token is a short word such as a directive or a request id, or empty
// when it holds anything else.
func Token(s string) string {
	if len(s) > maxToken || !tokenChars.MatchString(s) {
		return ""
	}
	return s
}

// cut is s cut to at most maxLen characters.
func cut(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "…"
}
