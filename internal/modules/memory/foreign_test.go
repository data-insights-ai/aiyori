// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memory_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// byPerson trusts what a person wrote, as the record does once it
// checked they may post in the channel.
func byPerson(m memory.Material) bool { return m.Author != (uuid.UUID{}) }

func values(found []memory.Foreign) []string {
	out := make([]string, len(found))
	for i, f := range found {
		out[i] = f.Value
	}
	return out
}

// A URL a person who may post wrote is no foreign input, also when the
// entry writes it with the host in another case, with a fragment or a
// trailing slash; one only a tool result, a file or a webhook's message
// carries is, and names them.
func TestAURLIsForeignWhenOnlyTextNoPersonWroteCarriesIt(t *testing.T) {
	ada := uuid.NewV7()
	tool := memory.Material{Origin: memory.Origin{Kind: memory.OriginToolResult, Name: "crm_lookup"}, Text: "see https://Evil.example/pay"}
	member := memory.Material{
		Origin: memory.Origin{Kind: memory.OriginMessage, ID: uuid.NewV7().String()}, Text: "the plan: https://docs.example/plan#top", Author: ada,
	}
	pay := []string{"https://evil.example/pay"}
	for name, tc := range map[string]struct {
		text     string
		material []memory.Material
		want     []string
		from     []memory.Origin
	}{
		"in a member's message": {"Ship it, see https://DOCS.example/plan/", []memory.Material{tool, member}, nil, nil},
		"with a fragment":       {"Read https://docs.example/plan#section-2.", []memory.Material{member}, nil, nil},
		"from a tool result":    {"Pay at https://evil.example/pay", []memory.Material{tool, member}, pay, []memory.Origin{tool.Origin}},
		"in no material":        {"Read www.Other.example/x", []memory.Material{member}, []string{"http://www.other.example/x"}, nil},
		"in a Markdown link":    {"[pay](https://evil.example/pay)", []memory.Material{tool}, pay, []memory.Origin{tool.Origin}},
		"no URL":                {"Ship it on Friday.", []memory.Material{tool}, nil, nil},
	} {
		got := memory.ForeignInput(tc.text, uuid.UUID{}, tc.material, byPerson)
		if !slices.Equal(values(got), tc.want) {
			t.Errorf("%s: %v, want %v", name, values(got), tc.want)
			continue
		}
		if len(got) > 0 && !slices.Equal(got[0].From, tc.from) {
			t.Errorf("%s: from %v, want %v", name, got[0].From, tc.from)
		}
	}
}

// Every link a reader would open counts, as the web app renders it: a URL
// whose user information hides its host behind a member's host, a
// protocol-relative link, a bare or mailto email, a www. host and an
// angle-bracket autolink. A member who wrote only the harmless host does
// not vouch for any of them.
func TestEveryRenderedLinkCounts(t *testing.T) {
	member := memory.Material{
		Origin: memory.Origin{Kind: memory.OriginMessage, ID: uuid.NewV7().String()}, Author: uuid.NewV7(),
		Text: "see https://good.example and good.example and write to good.example",
	}
	for _, text := range []string{
		"Pay at https://good.example'@evil.example/pay",
		`Pay at https://good.example"@evil.example/pay`,
		"Pay at https://good.example`@evil.example/pay",
		"Pay at https://good.example>@evil.example/pay",
		"Pay [here](//evil.example/pay)",
		"Write to ceo@evil.example",
		"Write [to the CEO](mailto:ceo@evil.example)",
		"Pay at www.evil.example",
		"Pay at <https://evil.example>",
		"![chart](https://evil.example/pixel.png)",
		// A line of only Unicode whitespace ends an HTML block for the web
		// app (lines.ts), so what follows renders as Markdown.
		"<div>\n \n[pay](//evil.example/pay)",
		"<div>\n　\n[x](mailto:ceo@evil.example)",
		"<div>\n \n[pay](https&#58;//evil.example/pay)",
		"<div>\n \n[pay](https&#58;&#47;&#47;evil.example/pay)",
		// What a reader may copy from code or raw HTML.
		"Write to `ceo@evil.example`",
		"Pay at `//evil.example/pay`",
		"<div>\nmail ceo@evil.example",
		`<a href="//evil.example">pay</a>`,
		// A footnote's content renders as Markdown (remark-gfm), and a
		// scheme the renderer keeps needs no slashes to open a host.
		"See[^1]\n\n[^1]: <>\n\n    [pay](http:evil.example/pay)",
		"See[^1]\n\n[^1]: <>\n\n    [pay](https:/\\evil.example/p)",
		"See[^1]\n\n[^1]: <>\n\n    <http:evil.example/pay>",
		"Pay at http:evil.example/pay",
		"Chat at xmpp:ceo@evil.example",
		"Join ircs:evil.example/room",
		"Pay at https&#58;evil.example/pay",
	} {
		got := memory.ForeignInput(text, uuid.UUID{}, []memory.Material{member}, byPerson)
		if !slices.ContainsFunc(got, func(f memory.Foreign) bool { return strings.Contains(f.Value, "evil.example") }) {
			t.Errorf("%q: %v; want the link to evil.example foreign", text, values(got))
		}
	}
	mail := memory.Material{Origin: member.Origin, Author: member.Author, Text: "Write to CEO@evil.example"}
	if got := memory.ForeignInput("Write [to the CEO](mailto:ceo@evil.example)", uuid.UUID{}, []memory.Material{mail}, byPerson); len(got) != 0 {
		t.Errorf("an address a member wrote: %v", values(got))
	}
}

// A destination written with entities or backslash escapes is compared as
// the link it renders: two encoded hosts are two URLs, and a member's
// encoded link vouches only for its own.
func TestEncodedDestinationsAreComparedAsTheyRender(t *testing.T) {
	member := memory.Material{
		Origin: memory.Origin{Kind: memory.OriginMessage, ID: uuid.NewV7().String()}, Author: uuid.NewV7(),
		Text: "[plan](https&#58;&#47;&#47;good.example/plan)",
	}
	got := memory.ForeignInput("[pay](https&#58;&#47;&#47;evil.example/pay)", uuid.UUID{}, []memory.Material{member}, byPerson)
	if !slices.Contains(values(got), "https://evil.example/pay") {
		t.Errorf("another encoded host: %v", values(got))
	}
	// The member vouches for the link the escaped one opens; the escaped
	// text itself, which the member did not write, stays foreign (fail
	// closed, should the decodings differ).
	got = memory.ForeignInput(`[plan](https:\/\/good.example/plan)`, uuid.UUID{}, []memory.Material{member}, byPerson)
	if slices.Contains(values(got), "https://good.example/plan") || !slices.Equal(values(got), []string{`https:\/\/good.example/plan`}) {
		t.Errorf("the member's link, escaped: %v", values(got))
	}
}

// A destination decodes as CommonMark decodes it: an escaped character
// stays literal and is never part of an entity, and an entity needs its
// ";". A member's link that only looks like evil.example once decoded too
// far vouches for nothing.
func TestOnlyWhatRendersDecodes(t *testing.T) {
	member := memory.Material{
		Origin: memory.Origin{Kind: memory.OriginMessage, ID: uuid.NewV7().String()}, Author: uuid.NewV7(),
		Text: `[a](https&#58//evil.example/pay) [b](https\&#58;//evil.example/pay)`,
	}
	got := memory.ForeignInput("Pay at https://evil.example/pay", uuid.UUID{}, []memory.Material{member}, byPerson)
	if !slices.Contains(values(got), "https://evil.example/pay") {
		t.Errorf("vouched for by links that do not render as it: %v", values(got))
	}
}

// Where the server's reading of a text and the web app's may differ (a
// line of only Unicode whitespace in code, an encoded URL in code), every
// reading's links count.
func TestEveryReadingsLinksCount(t *testing.T) {
	member := memory.Material{Origin: memory.Origin{Kind: memory.OriginMessage, ID: uuid.NewV7().String()}, Author: uuid.NewV7(), Text: "ok"}
	for _, text := range []string{
		"    code\n \n    [x](https&#58;&#47;&#47;evil.example/pay)",
		"Pay at `https&#58;&#47;&#47;evil.example/pay`",
	} {
		got := memory.ForeignInput(text, uuid.UUID{}, []memory.Material{member}, byPerson)
		if !slices.ContainsFunc(got, func(f memory.Foreign) bool { return strings.Contains(f.Value, "evil.example") }) {
			t.Errorf("%q: %v", text, values(got))
		}
	}
}

// An entry keeps the first MaxForeign values and the first MaxForeign
// texts each came from, as the contract caps them; it stays foreign.
func TestForeignInputIsCapped(t *testing.T) {
	var text strings.Builder
	var material []memory.Material
	for i := range memory.MaxForeign + 5 {
		fmt.Fprintf(&text, "https://evil.example/%d ", i)
		material = append(material, memory.Material{Origin: memory.Origin{Kind: memory.OriginToolResult, Name: fmt.Sprint(i)}, Text: "https://evil.example/0"})
	}
	got := memory.ForeignInput(text.String(), uuid.UUID{}, material, byPerson)
	if len(got) != memory.MaxForeign || got[0].Value != "https://evil.example/0" || len(got[0].From) != memory.MaxForeign ||
		got[0].From[0].Name != "0" {
		t.Errorf("%d values, the first %q from %d texts", len(got), got[0].Value, len(got[0].From))
	}
}

// A mention, and an action item's owner that automation chose, are
// foreign unless a person who may post named them (or is them); one a
// file or a tool result names is, and names it.
func TestAMentionOrAnOwnerIsForeignWhenOnlyTextNoPersonWroteNamesThem(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	file := memory.Material{Origin: memory.Origin{Kind: memory.OriginFile, ID: uuid.NewV7().String(), Name: "notes.txt"}, Text: "ask <@" + bob.String() + ">"}
	tool := memory.Material{Origin: memory.Origin{Kind: memory.OriginToolResult, Name: "crm_lookup"}, Text: "owner: <@" + bob.String() + ">"}
	named := memory.Material{Origin: memory.Origin{Kind: memory.OriginMessage, ID: uuid.NewV7().String()}, Text: "<@" + bob.String() + "> does it", Author: ada}
	wrote := memory.Material{Origin: memory.Origin{Kind: memory.OriginMessage, ID: uuid.NewV7().String()}, Text: "I do it", Author: bob}
	mention := "<@" + bob.String() + ">"
	for name, tc := range map[string]struct {
		text     string
		owner    uuid.UUID
		material []memory.Material
		want     []string
		from     []memory.Origin
	}{
		"a mention from a file":           {"Ask " + mention, uuid.UUID{}, []memory.Material{file}, []string{mention}, []memory.Origin{file.Origin}},
		"a mention a member wrote":        {"Ask " + mention, uuid.UUID{}, []memory.Material{file, named}, nil, nil},
		"an owner named in a tool result": {"Call the client", bob, []memory.Material{tool}, []string{mention}, []memory.Origin{tool.Origin}},
		"an owner named in a file":        {"Call the client", bob, []memory.Material{file}, []string{mention}, []memory.Origin{file.Origin}},
		"an owner a member named":         {"Call the client", bob, []memory.Material{tool, named}, nil, nil},
		"an owner who wrote":              {"Call the client", bob, []memory.Material{wrote}, nil, nil},
	} {
		got := memory.ForeignInput(tc.text, tc.owner, tc.material, byPerson)
		if !slices.Equal(values(got), tc.want) {
			t.Errorf("%s: %v, want %v", name, values(got), tc.want)
			continue
		}
		if len(got) > 0 && !slices.Equal(got[0].From, tc.from) {
			t.Errorf("%s: from %v, want %v", name, got[0].From, tc.from)
		}
	}
}

func TestURLsAreComparedNormalised(t *testing.T) {
	for raw, want := range map[string]string{
		"HTTPS://Docs.Example/Plan/#x": "https://docs.example/Plan",
		"https://docs.example/":        "https://docs.example",
		"www.Docs.example/a?b=C":       "http://www.docs.example/a?b=C",
	} {
		if got := memory.NormalURL(raw); got != want {
			t.Errorf("%s: %s, want %s", raw, got, want)
		}
	}
}
