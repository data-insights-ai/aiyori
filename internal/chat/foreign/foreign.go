// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package foreign finds, in what automation writes, the URLs and mentions
// that came from no person who may post in the channel
// (docs/explanation/documents-and-polls.md, "Foreign input does not act
// unseen"): the record and the documents make such a change a proposal.
package foreign

import (
	"slices"
	"uuid"
)

// OriginKind is what a text of a run's material is.
type OriginKind string

// The kinds of material (docs/explanation/documents-and-polls.md,
// "Foreign input does not act unseen").
const (
	// OriginMessage is a message of a conversation, by its id: the
	// record reads it again and trusts it only when its author is a
	// person who may post in the channel, never a relayed copy.
	OriginMessage OriginKind = "message"
	// OriginTrigger is what started a workflow run (a webhook's body, a
	// form's values) beside the messages it names.
	OriginTrigger OriginKind = "trigger"
	// OriginToolResult is what a tool or a connector answered.
	OriginToolResult OriginKind = "toolResult"
	// OriginFile is a file a run read.
	OriginFile OriginKind = "file"
	// OriginInstruction is what a person wrote for the run: a workflow
	// step's text as its owner wrote it, without the values it names.
	OriginInstruction OriginKind = "instruction"
)

// Origin is where a text of a run's material came from, which a proposal
// from foreign input names: its kind, and a message's id, which the
// record keeps only for a message of the entry's channel (no reader of
// the channel learns of what they cannot read).
type Origin struct {
	Kind OriginKind `json:"kind"`
	ID   string     `json:"id,omitempty"`
}

// Material is one text a run read or was given: where it came from and
// the person who wrote it, zero when no person did (a tool result, a
// file, a webhook's body, a model's output, a relayed message).
type Material struct {
	Origin Origin    `json:"origin"`
	Text   string    `json:"text,omitempty"`
	Author uuid.UUID `json:"author,omitzero"`
}

// Found is a URL or mention of an entry that its run's material carries
// only in text no person who may post in the channel wrote: Value is the
// URL normalised (NormalURL) or the mention's token, From the texts that
// carry it, none when the run itself wrote it.
type Found struct {
	Value string   `json:"value"`
	From  []Origin `json:"from,omitempty"`
}

// MaxFound is how many foreign values an entry keeps, and how many texts
// it names for each, the first found (the contract's maxItems): one is
// enough to make it a proposal, the rest only bound what is stored.
const MaxFound = 50

// Find returns the URLs and mentions of an entry's text, and its
// owner when automation chose them (owner; zero when a person did or
// there is none), that no text of material trusted carries: each with
// the texts that do carry it. trusted says whether a person who may post
// in the channel wrote a text; it is asked only for texts that carry one
// of the entry's values. An owner counts as named where a trusted text
// mentions them or they wrote it.
func Find(text string, owner uuid.UUID, material []Material, trusted func(Material) bool) []Found {
	values := Values(text)
	if owner != (uuid.UUID{}) {
		if m := MentionOf(owner); !slices.Contains(values, m) {
			values = append(values, m)
		}
	}
	return FindValues(values, material, trusted)
}

// FindValues is Find for values its caller read (Values).
func FindValues(values []string, material []Material, trusted func(Material) bool) []Found {
	if len(values) == 0 {
		return nil
	}
	carried := make([]map[string]bool, len(material))
	for i, m := range material {
		carried[i] = map[string]bool{}
		for _, v := range Values(m.Text) {
			carried[i][v] = true
		}
		if m.Author != (uuid.UUID{}) {
			carried[i][MentionOf(m.Author)] = true
		}
	}
	return find(values, material, carried, trusted)
}

// FindCarried is FindValues for values that are no URL and no mention:
// carries says whether a text holds one.
func FindCarried(values []string, material []Material, trusted func(Material) bool, carries func(text, value string) bool) []Found {
	carried := make([]map[string]bool, len(material))
	for i, m := range material {
		carried[i] = map[string]bool{}
		for _, v := range values {
			carried[i][v] = carries(m.Text, v)
		}
	}
	return find(values, material, carried, trusted)
}

// find is each of values no text trusted carries; carried are the values
// of each text of material.
func find(values []string, material []Material, carried []map[string]bool, trusted func(Material) bool) []Found {
	isTrusted := map[int]bool{}
	trustedAt := func(i int) bool {
		t, asked := isTrusted[i]
		if !asked {
			t = trusted(material[i])
			isTrusted[i] = t
		}
		return t
	}
	var out []Found
	for _, v := range values {
		if f, foreign := carriedBy(v, material, carried, trustedAt); foreign {
			out = append(out, f)
		}
		if len(out) == MaxFound {
			break
		}
	}
	return out
}

// carriedBy is v with the texts of material that carry it, and whether
// it is foreign: no trusted text carries it.
func carriedBy(v string, material []Material, carried []map[string]bool, trusted func(int) bool) (Found, bool) {
	f := Found{Value: v}
	for i, m := range material {
		if !carried[i][v] {
			continue
		}
		if trusted(i) {
			return Found{}, false
		}
		// Past the cap a text is still asked whether it vouches for v. Texts
		// named alike (two tool results, by their kind) are named once.
		if len(f.From) < MaxFound && !slices.Contains(f.From, m.Origin) {
			f.From = append(f.From, m.Origin)
		}
	}
	return f, true
}
