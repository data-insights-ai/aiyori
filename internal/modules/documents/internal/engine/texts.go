// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import prosemirror "github.com/zweiundeins/prosemirror-go"

// Texts are the texts of the document's blocks of text (paragraphs,
// headings, code), empty ones too, in their order: the web app finds a
// block by its place in it (web/src/features/documents/editor/found.ts).
func (d Doc) Texts() []string {
	var out []string
	d.node.Descendants(func(n *prosemirror.Node, _ int, _ *prosemirror.Node, _ int) bool {
		if !n.IsTextblock() {
			return true
		}
		out = append(out, n.TextBetween(0, n.Content().Size(), " ", leafText))
		return false
	})
	return out
}

// leafText is what stands for a leaf that is no text: a mention's token,
// else a space.
func leafText(n *prosemirror.Node) string {
	if n.Type().Name() == "mention" {
		return "<@" + n.AttrString("id") + ">"
	}
	return " "
}
