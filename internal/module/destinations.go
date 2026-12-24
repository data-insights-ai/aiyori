// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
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

// Revealed is s with each character that shows as nothing or turns text
// around by its code point (⟨U+202E⟩), as the web app's confirmation shows
// what a person says yes to (web/src/features/assistant/visible.ts).
func Revealed(s string) string {
	var b strings.Builder
	for _, r := range s {
		if hidden(r) {
			fmt.Fprintf(&b, "⟨U+%04X⟩", r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func hidden(r rune) bool {
	return r == 0x2800 || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) ||
		unicode.Is(unicode.Variation_Selector, r)
}

// Destination is one place a call of a tool sends to, in the one form
// rules match (ToolDestination.Normal).
type Destination struct {
	Kind  DestinationKind
	Value string
}

// Implicit says the destination stands for recipients the call does not
// name: a reply's thread, an event's attendees (ResolveDestinations).
func (d Destination) Implicit() bool {
	return d.Kind == DestinationThread || d.Kind == DestinationEvent
}

// DestinationsOf are where a call of t sends: each string, or string in
// a list, of the inputs t names as destinations, each in its one form. An
// address in input takes that form too, so what runs is what was checked;
// an id or a link stays as written, since the module reads the same id
// from it and a mail's link names the account to use. A value that has no
// such form is an error saying which input must be what: a rule could not
// tell where the call goes.
func (t AssistantTool) DestinationsOf(input map[string]any) ([]Destination, error) {
	var out []Destination
	norm := func(d ToolDestination, v any) (any, error) {
		s, ok := v.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return v, nil
		}
		value, err := d.Normal(s)
		if err != nil {
			return nil, errNoDestination(d.Input + ": " + err.Error())
		}
		out = append(out, Destination{Kind: d.Kind, Value: value})
		if d.Kind != DestinationMail {
			// A link stays as written: a mail's carries its account
			// (authuser), and the module takes the same id from it
			// (IDFormat) as was checked here.
			return v, nil
		}
		return value, nil
	}
	for _, d := range t.Destinations {
		switch v := input[d.Input].(type) {
		case []any:
			for i, item := range v {
				n, err := norm(d, item)
				if err != nil {
					return nil, err
				}
				v[i] = n
			}
		case nil:
		default:
			n, err := norm(d, v)
			if err != nil {
				return nil, err
			}
			input[d.Input] = n
		}
	}
	return out, nil
}

// GuardsOf are the guarded actions a call of t with input is: t's own,
// and those of the boolean inputs it sets (GuardWhen).
func (t AssistantTool) GuardsOf(input map[string]any) []Guard {
	out := slices.Clone(t.Guards)
	for name, g := range t.GuardWhen {
		if input[name] == true {
			out = append(out, g)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// ResolveDestinations replaces the implicit ones of ds by the addresses
// the module says the call name with input reaches, so rules and checks
// see them (docs/explanation/trust-rules.md). Without an answer they stay:
// unknown and outside the organization.
func ResolveDestinations(
	ctx context.Context, src AssistantRecipients, at AssistantToolContext, name string, input map[string]any, ds []Destination,
) []Destination {
	if !slices.ContainsFunc(ds, Destination.Implicit) {
		return ds
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return ds
	}
	to, err := src.Recipients(ctx, at, name, raw)
	if err != nil {
		return ds
	}
	out := slices.DeleteFunc(slices.Clone(ds), Destination.Implicit)
	for _, a := range to {
		value, err := ToolDestination{Kind: DestinationMail}.Normal(a)
		if err != nil {
			return ds
		}
		if d := (Destination{Kind: DestinationMail, Value: value}); !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}
