// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
)

// OriginKind is what a text of a run's material is.
type OriginKind string

// The kinds of material (docs/adr/0038-channel-document-and-polls.md,
// "Foreign input does not act unseen").
const (
	// OriginMessage is a message of a conversation, by its id: the
	// record reads it again and trusts it only when its author is a
	// person who may post in the channel, never a relayed copy.
	OriginMessage OriginKind = "message"
	// OriginTrigger is what started a workflow run (a webhook's body, a
	// form's values) beside the messages it names.
	OriginTrigger OriginKind = "trigger"
	// OriginToolResult is what a tool or a connector answered, by the
	// tool's name.
	OriginToolResult OriginKind = "toolResult"
	// OriginFile is a file a run read, by its id and name.
	OriginFile OriginKind = "file"
	// OriginInstruction is what a person wrote for the run: a workflow
	// step's text as its owner wrote it, without the values it names.
	OriginInstruction OriginKind = "instruction"
)

// Origin is where a text of a run's material came from, which a proposal
// from foreign input names: a message's id, a tool's name, a file's id
// and name.
type Origin struct {
	Kind OriginKind
	ID   string
	Name string
}

// Material is one text a run read or was given: where it came from and
// the person who wrote it, zero when no person did (a tool result, a
// file, a webhook's body, a model's output, a relayed message).
type Material struct {
	Origin Origin
	Text   string
	Author uuid.UUID
}

// Foreign is a URL or mention of an entry that its run's material carries
// only in text no person who may post in the channel wrote: Value is the
// URL normalised (NormalURL) or the mention's token, From the texts that
// carry it, none when the run itself wrote it.
type Foreign struct {
	Value string
	From  []Origin
}

// urlPattern finds what a reader would open as a link: anything with a
// scheme, and a bare www. host as GitHub Flavored Markdown links it. It
// reads the raw text, code included, so nothing slips past as "not a
// link" that a reader may still copy.
var urlPattern = regexp.MustCompile(`(?i)(?:\b[a-z][a-z0-9+.-]*://|\bwww\.)[^\s<>"'\x60]+`)

// ForeignInput returns the URLs and mentions of an entry's text, and its
// owner when automation chose them (owner; zero when a person did or
// there is none), that no text of material trusted carries: each with
// the texts that do carry it. trusted says whether a person who may post
// in the channel wrote a text; it is asked only for texts that carry one
// of the entry's values. An owner counts as named where a trusted text
// mentions them or they wrote it.
func ForeignInput(text string, owner uuid.UUID, material []Material, trusted func(Material) bool) []Foreign {
	values := urlsOf(text)
	values = append(values, mentionsOf(text)...)
	if owner != (uuid.UUID{}) {
		if m := mentionOf(owner); !slices.Contains(values, m) {
			values = append(values, m)
		}
	}
	if len(values) == 0 {
		return nil
	}
	carried := make([][]string, len(material))
	for i, m := range material {
		carried[i] = append(urlsOf(m.Text), mentionsOf(m.Text)...)
		if m.Author != (uuid.UUID{}) {
			carried[i] = append(carried[i], mentionOf(m.Author))
		}
	}
	isTrusted := map[int]bool{}
	trustedAt := func(i int) bool {
		t, asked := isTrusted[i]
		if !asked {
			t = trusted(material[i])
			isTrusted[i] = t
		}
		return t
	}
	var out []Foreign
	for _, v := range values {
		if f, foreign := carriedBy(v, material, carried, trustedAt); foreign {
			out = append(out, f)
		}
	}
	return out
}

// carriedBy is v with the texts of material that carry it, and whether
// it is foreign: no trusted text carries it.
func carriedBy(v string, material []Material, carried [][]string, trusted func(int) bool) (Foreign, bool) {
	f := Foreign{Value: v}
	for i, m := range material {
		if !slices.Contains(carried[i], v) {
			continue
		}
		if trusted(i) {
			return Foreign{}, false
		}
		f.From = append(f.From, m.Origin)
	}
	return f, true
}

// urlsOf are the distinct URLs of text, normalised.
func urlsOf(text string) []string {
	var out []string
	for _, raw := range urlPattern.FindAllString(text, -1) {
		if u := NormalURL(trimURL(raw)); u != "" && !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	return out
}

// trimURL drops what ends a sentence or a Markdown link after a URL: a
// trailing punctuation mark, and a closing bracket the URL does not open.
func trimURL(raw string) string {
	for raw != "" {
		last := raw[len(raw)-1]
		switch {
		case strings.IndexByte(".,;:!?*_~", last) >= 0:
		case last == ')' && strings.Count(raw, "(") < strings.Count(raw, ")"):
		case last == ']' && strings.Count(raw, "[") < strings.Count(raw, "]"):
		default:
			return raw
		}
		raw = raw[:len(raw)-1]
	}
	return raw
}

// NormalURL is a URL as the foreign-input rule compares it: scheme and
// host in lower case, without fragment and trailing slash; a bare www.
// host gets http, as GitHub Flavored Markdown links it.
func NormalURL(raw string) string {
	if strings.HasPrefix(strings.ToLower(raw), "www.") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		before, _, _ := strings.Cut(raw, "#")
		return strings.TrimRight(strings.ToLower(before), "/")
	}
	u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	u.Fragment, u.RawFragment = "", ""
	return strings.TrimRight(u.String(), "/")
}

// mentionsOf are the tokens of the people, groups and broadcast text
// mentions, as chat counts them (mentions.Parse).
func mentionsOf(text string) []string {
	set := mentions.Parse(text)
	out := make([]string, 0, len(set.People)+len(set.Groups)+1)
	for _, id := range set.People {
		out = append(out, mentionOf(id))
	}
	for _, id := range set.Groups {
		out = append(out, "<@group:"+id.String()+">")
	}
	if set.Broadcast != "" {
		out = append(out, "<@"+string(set.Broadcast)+">")
	}
	return out
}

func mentionOf(id uuid.UUID) string { return "<@" + id.String() + ">" }
