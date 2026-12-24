// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package foreign_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
)

// byPerson trusts what a person wrote, as the record does once it
// checked they may post in the channel.
func byPerson(m foreign.Material) bool { return m.Author != (uuid.UUID{}) }

func values(found []foreign.Found) []string {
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
	tool := foreign.Material{Origin: foreign.Origin{Kind: foreign.OriginToolResult}, Text: "see https://Evil.example/pay"}
	member := foreign.Material{
		Origin: foreign.Origin{Kind: foreign.OriginMessage, ID: uuid.NewV7().String()}, Text: "the plan: https://docs.example/plan#top", Author: ada,
	}
	pay := []string{"https://evil.example/pay"}
	for name, tc := range map[string]struct {
		text     string
		material []foreign.Material
		want     []string
		from     []foreign.Origin
	}{
		"in a member's message": {"Ship it, see https://DOCS.example/plan/", []foreign.Material{tool, member}, nil, nil},
		"with a fragment":       {"Read https://docs.example/plan#section-2.", []foreign.Material{member}, nil, nil},
		"from a tool result":    {"Pay at https://evil.example/pay", []foreign.Material{tool, member}, pay, []foreign.Origin{tool.Origin}},
		"in no material":        {"Read www.Other.example/x", []foreign.Material{member}, []string{"http://www.other.example/x"}, nil},
		"in a Markdown link":    {"[pay](https://evil.example/pay)", []foreign.Material{tool}, pay, []foreign.Origin{tool.Origin}},
		"no URL":                {"Ship it on Friday.", []foreign.Material{tool}, nil, nil},
	} {
		got := foreign.Find(tc.text, uuid.UUID{}, tc.material, byPerson)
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
	member := foreign.Material{
		Origin: foreign.Origin{Kind: foreign.OriginMessage, ID: uuid.NewV7().String()}, Author: uuid.NewV7(),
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
		got := foreign.Find(text, uuid.UUID{}, []foreign.Material{member}, byPerson)
		if !slices.ContainsFunc(got, func(f foreign.Found) bool { return strings.Contains(f.Value, "evil.example") }) {
			t.Errorf("%q: %v; want the link to evil.example foreign", text, values(got))
		}
	}
	mail := foreign.Material{Origin: member.Origin, Author: member.Author, Text: "Write to CEO@evil.example"}
	if got := foreign.Find("Write [to the CEO](mailto:ceo@evil.example)", uuid.UUID{}, []foreign.Material{mail}, byPerson); len(got) != 0 {
		t.Errorf("an address a member wrote: %v", values(got))
	}
}

// A destination written with entities or backslash escapes is compared as
// the link it renders: two encoded hosts are two URLs, and a member's
// encoded link vouches only for its own.
func TestEncodedDestinationsAreComparedAsTheyRender(t *testing.T) {
	member := foreign.Material{
		Origin: foreign.Origin{Kind: foreign.OriginMessage, ID: uuid.NewV7().String()}, Author: uuid.NewV7(),
		Text: "[plan](https&#58;&#47;&#47;good.example/plan)",
	}
	got := foreign.Find("[pay](https&#58;&#47;&#47;evil.example/pay)", uuid.UUID{}, []foreign.Material{member}, byPerson)
	if !slices.Contains(values(got), "https://evil.example/pay") {
		t.Errorf("another encoded host: %v", values(got))
	}
	// The member vouches for the link the escaped one opens; the escaped
	// text itself, which the member did not write, stays foreign (fail
	// closed, should the decodings differ).
	got = foreign.Find(`[plan](https:\/\/good.example/plan)`, uuid.UUID{}, []foreign.Material{member}, byPerson)
	if slices.Contains(values(got), "https://good.example/plan") || !slices.Equal(values(got), []string{`https:\/\/good.example/plan`}) {
		t.Errorf("the member's link, escaped: %v", values(got))
	}
}

// A destination decodes as CommonMark decodes it: an escaped character
// stays literal and is never part of an entity, and an entity needs its
// ";". A member's link that only looks like evil.example once decoded too
// far vouches for nothing.
func TestOnlyWhatRendersDecodes(t *testing.T) {
	member := foreign.Material{
		Origin: foreign.Origin{Kind: foreign.OriginMessage, ID: uuid.NewV7().String()}, Author: uuid.NewV7(),
		Text: `[a](https&#58//evil.example/pay) [b](https\&#58;//evil.example/pay)`,
	}
	got := foreign.Find("Pay at https://evil.example/pay", uuid.UUID{}, []foreign.Material{member}, byPerson)
	if !slices.Contains(values(got), "https://evil.example/pay") {
		t.Errorf("vouched for by links that do not render as it: %v", values(got))
	}
}

// Where the server's reading of a text and the web app's may differ (a
// line of only Unicode whitespace in code, an encoded URL in code), every
// reading's links count.
func TestEveryReadingsLinksCount(t *testing.T) {
	member := foreign.Material{Origin: foreign.Origin{Kind: foreign.OriginMessage, ID: uuid.NewV7().String()}, Author: uuid.NewV7(), Text: "ok"}
	for _, text := range []string{
		"    code\n \n    [x](https&#58;&#47;&#47;evil.example/pay)",
		"Pay at `https&#58;&#47;&#47;evil.example/pay`",
	} {
		got := foreign.Find(text, uuid.UUID{}, []foreign.Material{member}, byPerson)
		if !slices.ContainsFunc(got, func(f foreign.Found) bool { return strings.Contains(f.Value, "evil.example") }) {
			t.Errorf("%q: %v", text, values(got))
		}
	}
}

// An entry keeps the first MaxForeign values and the first MaxForeign
// texts each came from, as the contract caps them; it stays foreign.
func TestForeignInputIsCapped(t *testing.T) {
	var text strings.Builder
	var material []foreign.Material
	for i := range foreign.MaxFound + 5 {
		fmt.Fprintf(&text, "https://evil.example/%d ", i)
		material = append(material, foreign.Material{Origin: foreign.Origin{Kind: foreign.OriginMessage, ID: fmt.Sprint(i)}, Text: "https://evil.example/0"})
	}
	got := foreign.Find(text.String(), uuid.UUID{}, material, byPerson)
	if len(got) != foreign.MaxFound || got[0].Value != "https://evil.example/0" || len(got[0].From) != foreign.MaxFound ||
		got[0].From[0].ID != "0" {
		t.Errorf("%d values, the first %q from %d texts", len(got), got[0].Value, len(got[0].From))
	}
}

// A mention, and an action item's owner that automation chose, are
// foreign unless a person who may post named them (or is them); one a
// file or a tool result names is, and names it.
func TestAMentionOrAnOwnerIsForeignWhenOnlyTextNoPersonWroteNamesThem(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	file := foreign.Material{Origin: foreign.Origin{Kind: foreign.OriginFile}, Text: "ask <@" + bob.String() + ">"}
	tool := foreign.Material{Origin: foreign.Origin{Kind: foreign.OriginToolResult}, Text: "owner: <@" + bob.String() + ">"}
	named := foreign.Material{Origin: foreign.Origin{Kind: foreign.OriginMessage, ID: uuid.NewV7().String()}, Text: "<@" + bob.String() + "> does it", Author: ada}
	wrote := foreign.Material{Origin: foreign.Origin{Kind: foreign.OriginMessage, ID: uuid.NewV7().String()}, Text: "I do it", Author: bob}
	mention := "<@" + bob.String() + ">"
	for name, tc := range map[string]struct {
		text     string
		owner    uuid.UUID
		material []foreign.Material
		want     []string
		from     []foreign.Origin
	}{
		"a mention from a file":           {"Ask " + mention, uuid.UUID{}, []foreign.Material{file}, []string{mention}, []foreign.Origin{file.Origin}},
		"a mention a member wrote":        {"Ask " + mention, uuid.UUID{}, []foreign.Material{file, named}, nil, nil},
		"an owner named in a tool result": {"Call the client", bob, []foreign.Material{tool}, []string{mention}, []foreign.Origin{tool.Origin}},
		"an owner named in a file":        {"Call the client", bob, []foreign.Material{file}, []string{mention}, []foreign.Origin{file.Origin}},
		"an owner a member named":         {"Call the client", bob, []foreign.Material{tool, named}, nil, nil},
		"an owner who wrote":              {"Call the client", bob, []foreign.Material{wrote}, nil, nil},
	} {
		got := foreign.Find(tc.text, tc.owner, tc.material, byPerson)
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
		if got := foreign.NormalURL(raw); got != want {
			t.Errorf("%s: %s, want %s", raw, got, want)
		}
	}
}

func TestWhatADocumentShowsCountsWhole(t *testing.T) {
	link := "https://good.example/</../evil?a=1"
	got := foreign.ValuesShown("read https://a.example/b, `www.c.example`", []string{link, link}, []string{"<@here>"})
	want := []string{foreign.NormalURL(link), "https://a.example/b", "http://www.c.example", "<@here>"}
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	good := []foreign.Material{{Text: "https://good.example/"}}
	if found := foreign.FindValues(got[:1], good, func(foreign.Material) bool { return true }); len(found) != 1 {
		t.Error("a link counts as the address it starts with")
	}
}

// A text too costly to read is foreign itself, unless a trusted one says
// the same.
func TestACostlyTextIsForeign(t *testing.T) {
	text := strings.Repeat("[a](", 20<<10)
	for want, material := range map[int][]foreign.Material{1: nil, 0: {{Text: text}}} {
		if found := foreign.Find(text, uuid.UUID{}, material, func(foreign.Material) bool { return true }); len(found) != want {
			t.Errorf("%d found, want %d", len(found), want)
		}
	}
}

func TestClaimedMaterialNamesNoAuthor(t *testing.T) {
	got := foreign.Claimed([]foreign.Material{
		{Origin: foreign.Origin{Kind: foreign.OriginInstruction}, Text: "a", Author: uuid.NewV7()},
		{Origin: foreign.Origin{Kind: "document"}, Text: "b"},
	})
	if want := []foreign.Material{{Origin: foreign.Origin{Kind: foreign.OriginInstruction}, Text: "a"}}; !slices.Equal(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}

// A text only the web app's reading of blank lines makes costly counts
// too: there an HTML block hides from goldmark what renders.
func TestATextCostlyAsTheWebReadsItIsForeign(t *testing.T) {
	text := "<div>\n\u3000\n" + strings.Repeat("[a](", 20<<10)
	found := foreign.Find(text, uuid.UUID{}, nil, func(foreign.Material) bool { return true })
	if len(found) != 1 || !strings.HasPrefix(found[0].Value, "markup:") {
		t.Errorf("found %q", values(found))
	}
}
