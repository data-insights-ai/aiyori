// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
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

// Says is what documents say to who reads them, for the foreign-input
// rule (internal/chat/foreign): their mentions and the addresses of
// their links, each on a line of its own before all words, where nothing written
// in the words makes them read as code.
func Says(docs ...Doc) string {
	var lines, words []string
	add := func(s string) {
		if !slices.Contains(lines, s) {
			lines = append(lines, s)
		}
	}
	for _, d := range docs {
		if d.None() {
			continue
		}
		d.node.Descendants(func(n *prosemirror.Node, _ int, _ *prosemirror.Node, _ int) bool {
			if n.Type().Name() == "mention" {
				add("<@" + n.AttrString("id") + ">")
			}
			for _, m := range n.Marks() {
				if m.Type().Name() == "link" {
					add(m.AttrString("href"))
				}
			}
			return true
		})
		words = append(words, d.node.TextBetween(0, d.node.Content().Size(), "\n", func(*prosemirror.Node) string { return " " }))
	}
	return strings.Join(append(lines, words...), "\n\n")
}
