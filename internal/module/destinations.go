// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"cmp"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"unicode"
)

// IDFormat is how a provider writes the ids of one kind of destination
// (ToolDestination.Format): an id itself, or a link to it, which a rule
// matches by its id alone (docs/explanation/trust-rules.md). It is data, so it reaches the work
// role with the tool's spec; the patterns are RE2.
type IDFormat struct {
	// ID matches a whole id (it is anchored).
	ID string `json:"id"`
	// Links match the links to one, in order; the first group is its id.
	Links []string `json:"links,omitempty"`
	// Params are the links that name one in a query parameter, tried
	// after Links.
	Params []LinkParam `json:"params,omitempty"`
	// Names says what a value must be, for the model's refusal: "a Drive
	// file's or folder's id or link".
	Names string `json:"names"`
}

// IDOf is the id the first of f's links that matches s names, or s
// itself: the tools take either. s is trimmed first.
func (f IDFormat) IDOf(s string) string {
	s = strings.TrimSpace(s)
	for _, link := range f.Links {
		re, err := compiled(link)
		if err != nil {
			continue
		}
		if m := re.FindStringSubmatch(s); len(m) > 1 {
			return m[1]
		}
	}
	for _, p := range f.Params {
		if id := p.idOf(s); id != "" {
			return id
		}
	}
	return s
}

// LinkParam is a link that names an id in a query parameter: one of
// Host (any scheme, no port) whose parameter Name is not empty. It is
// read as a browser reads it, by the URL parser: the first such
// parameter, a link with a control character none, so the id a rule
// matches is the file the link opens.
type LinkParam struct {
	Host string `json:"host"`
	Name string `json:"name"`
}

// idOf is the id link names, or "".
func (p LinkParam) idOf(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Host != p.Host {
		return ""
	}
	return u.Query().Get(p.Name)
}

// Normal is s in the one form trust rules match for d's kind (docs/explanation/trust-rules.md):
// an address lower case without its name, refused when disguised
// (Disguised); any other kind its id by d.Format, from the id or a link.
// A value without that form is refused, with what it must be.
func (d ToolDestination) Normal(s string) (string, error) {
	if d.Kind == DestinationMail {
		a, err := mail.ParseAddress(strings.TrimSpace(s))
		if err != nil || Disguised(s) || Disguised(a.Address) {
			return "", errNoDestination("an email address")
		}
		return strings.ToLower(a.Address), nil
	}
	id := d.Format.IDOf(s)
	if re, err := compiled(`^(?:` + d.Format.ID + `)$`); err == nil && d.Format.ID != "" && re.MatchString(id) {
		return id, nil
	}
	return "", errNoDestination(cmp.Or(d.Format.Names, "an id"))
}

// errNoDestination is a destination without the form rules match.
type errNoDestination string

func (e errNoDestination) Error() string { return string(e) }

// patterns are the formats' patterns compiled, as a run checks many
// calls of few tools.
var patterns sync.Map // string: *regexp.Regexp or error

func compiled(pattern string) (*regexp.Regexp, error) {
	if v, ok := patterns.Load(pattern); ok {
		if re, ok := v.(*regexp.Regexp); ok {
			return re, nil
		}
		return nil, v.(error)
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		patterns.Store(pattern, err)
		return nil, err
	}
	patterns.Store(pattern, re)
	return re, nil
}

// Disguised reports whether s holds a character that shows as nothing or
// turns text around: a format character (Unicode Cf: bidirectional
// overrides and isolates, zero-width spaces and joiners, tags), any other
// default-ignorable one (fillers such as U+3164, U+115F, U+FFA0, the
// combining grapheme joiner, variation selectors) or the blank Braille
// pattern U+2800. It also refuses a MIME encoded-word (=?), which a mail
// program decodes into such characters after it was checked. In an
// address, a name or a subject one can make what the person confirms read
// otherwise than what goes out, so a tool's change and a mail destination
// refuse them. The web app's confirmation shows the same set by code
// point (CallInput).
func Disguised(s string) bool {
	return strings.Contains(s, "=?") || strings.ContainsFunc(s, hidden)
}

func hidden(r rune) bool {
	return r == 0x2800 || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) ||
		unicode.Is(unicode.Variation_Selector, r)
}
