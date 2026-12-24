// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"maps"
	"slices"
	"strings"

	prosemirror "github.com/zweiundeins/prosemirror-go"
)

// Mentions are the people and groups the document mentions, each once in
// the order they come, as the token of a message holds them. A mention of
// the whole channel is none: a document tells nobody but whom it names.
func (d Doc) Mentions() []string {
	var out []string
	seen := map[string]bool{"channel": true, "here": true}
	d.node.Descendants(func(n *prosemirror.Node, _ int, _ *prosemirror.Node, _ int) bool {
		if id := n.AttrString("id"); n.Type().Name() == "mention" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
		return true
	})
	return out
}

// WrittenAs is how a mention of id reads in stored steps, the engine's own
// JSON, where text cannot hold this.
func WrittenAs(id string) string { return `"attrs":{"id":"` + id + `"` }

// Said is what documents say to who reads them, for the foreign-input rule
// (internal/chat/foreign): Links are the addresses links open, each whole,
// Mentions the tokens of who is mentioned, Words the text beside, with that
// of live blocks' parameters.
type Said struct {
	Links, Mentions []string
	Words           string
}

// Says is what docs say.
func Says(docs ...Doc) Said {
	var out Said
	var words []string
	for _, d := range docs {
		if d.None() {
			continue
		}
		d.node.Descendants(func(n *prosemirror.Node, _ int, _ *prosemirror.Node, _ int) bool {
			switch n.Type().Name() {
			case "mention":
				out.Mentions = append(out.Mentions, "<@"+n.AttrString("id")+">")
			case liveBlock:
				words = textsOf(words, paramsOf(n))
			}
			for _, m := range n.Marks() {
				if m.Type().Name() == "link" {
					out.Links = append(out.Links, m.AttrString("href"))
				}
			}
			return true
		})
		words = append(words, d.node.TextBetween(0, d.node.Content().Size(), "\n", func(*prosemirror.Node) string { return " " }))
	}
	out.Words = strings.Join(words, "\n")
	return out
}

// textsOf adds every text within a parameter's value to words.
func textsOf(words []string, v any) []string {
	switch v := v.(type) {
	case string:
		return append(words, v)
	case []any:
		for _, one := range v {
			words = textsOf(words, one)
		}
	case map[string]any:
		for _, name := range slices.Sorted(maps.Keys(v)) {
			words = textsOf(words, v[name])
		}
	}
	return words
}
