// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import prosemirror "github.com/zweiundeins/prosemirror-go"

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
