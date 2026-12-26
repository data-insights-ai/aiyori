// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

// The texts of a draft, without the ids, names and addresses of the
// workspace they were written in.

import (
	"cmp"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
	"uuid"
)

// Names are the workspace's a draft's texts may not keep.
type Names struct {
	// People are the accounts' names, agents too.
	People []string
	// Channels are the channels' ids by their names.
	Channels map[string]string
	// Address is where the workspace is reached (PUBLIC_URL).
	Address string
}

var (
	runReference = regexp.MustCompile(`\{\{\s*(?:trigger|steps)\.[A-Za-z0-9_.-]+\s*\}\}`)
	mentionToken = regexp.MustCompile(`<@(?:group:)?[0-9a-fA-F-]{36}>`)
	anID         = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	anEmail      = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+`)
	aChannel     = regexp.MustCompile(`#([A-Za-z0-9][A-Za-z0-9_-]{0,79})`)
)

// exampleEmail and exampleHost stand for the workspace's.
const (
	exampleEmail = "name@example.com"
	exampleHost  = "example.com"
)

// clean is a text of slot s for the draft: a run's references stay, and
// around them ids, mentions, names and addresses give way. A channel or a
// data set the draft has a parameter for is that parameter where s takes it.
func (d *Draft) clean(s slot, text string) string {
	// No parameter of this template.
	text = paramRef.ReplaceAllStringFunc(text, func(ref string) string { return strings.Trim(ref, "{} ") })
	var b strings.Builder
	last := 0
	for _, at := range runReference.FindAllStringIndex(text, -1) {
		b.WriteString(d.cleanPlain(s, text[last:at[0]]))
		b.WriteString(text[at[0]:at[1]])
		last = at[1]
	}
	b.WriteString(d.cleanPlain(s, text[last:]))
	return b.String()
}

func (d *Draft) cleanPlain(s slot, text string) string {
	text = mentionToken.ReplaceAllString(text, d.words.someone)
	text = anEmail.ReplaceAllString(text, exampleEmail)
	if d.address != nil {
		text = d.address.ReplaceAllString(text, exampleHost)
	}
	text = d.withoutPeople(text)
	text = aChannel.ReplaceAllStringFunc(text, func(found string) string {
		id, known := d.names.Channels[strings.ToLower(found[1:])]
		if !known {
			return found
		}
		if name := d.refs[refKey(TypeChannel, id)]; name != "" && name != directName && s.names {
			return "#" + paramOf(name)
		}
		return "#" + strings.ToLower(d.words.labels[TypeChannel])
	})
	return anID.ReplaceAllStringFunc(text, func(id string) string {
		for _, t := range idTypes {
			if name := d.refs[refKey(t, id)]; name != "" && name != directName && s.ids {
				return paramOf(name)
			}
		}
		return uuid.UUID{}.String()
	})
}

// withoutPeople is text without the accounts' names as whole words, the
// longest first, so that no part of a name stays. The agent's own is the
// template's.
func (d *Draft) withoutPeople(text string) string { return d.without(text, false) }

func (d *Draft) without(text string, anyCase bool) string {
	lower := strings.ToLower(text)
	for _, name := range d.people {
		// A pattern is made only for a name whose first word is there.
		if strings.Contains(lower, strings.ToLower(name[0])) {
			text = replaceWord(text, namePattern(name, anyCase || len(name) > 1), d.words.someone)
		}
	}
	return text
}

// personNames are names in their words, but the agent's own, the longest
// first.
func personNames(names []string, own string) [][]string {
	names = slices.DeleteFunc(slices.Clone(names), func(name string) bool { return strings.TrimSpace(name) == "" || name == own })
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(len(b), len(a)), cmp.Compare(a, b)) })
	names = slices.Compact(names)
	out := make([][]string, len(names))
	for i, name := range names {
		out[i] = strings.Fields(name)
	}
	return out
}

// namePattern finds a name with any separator between its words, as a path
// or a link writes it. In a text one word alone is found only as it is
// written, since many are words of a language too.
func namePattern(name []string, anyCase bool) *regexp.Regexp {
	quoted := make([]string, len(name))
	for i, word := range name {
		quoted[i] = regexp.QuoteMeta(word)
	}
	pattern := strings.Join(quoted, `[\s._-]+`)
	if anyCase {
		pattern = "(?i)" + pattern
	}
	return regexp.MustCompile(pattern)
}

// addressPattern finds the host of address, with or without its scheme and
// port; nil without one.
func addressPattern(address string) *regexp.Regexp {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" {
		return nil
	}
	return regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(u.Hostname()) + `(?::\d+)?\b`)
}

// replaceWord is text with what name finds, where no letter or digit goes
// on, as with.
func replaceWord(text string, name *regexp.Regexp, with string) string {
	inWord := func(r rune, size int) bool { return size > 0 && (unicode.IsLetter(r) || unicode.IsDigit(r)) }
	var b strings.Builder
	last := 0
	for _, at := range name.FindAllStringIndex(text, -1) {
		before, n := utf8.DecodeLastRuneInString(text[:at[0]])
		after, m := utf8.DecodeRuneInString(text[at[1]:])
		if inWord(before, n) || inWord(after, m) {
			continue
		}
		b.WriteString(text[last:at[0]])
		b.WriteString(with)
		last = at[1]
	}
	b.WriteString(text[last:])
	return b.String()
}

// IDsIn are the ids text holds, each once: what a document's live blocks
// show.
func IDsIn(text string) []string {
	return slices.Compact(slices.Sorted(slices.Values(anID.FindAllString(text, -1))))
}
