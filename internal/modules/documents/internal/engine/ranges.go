// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"encoding/json/jsontext"
	"fmt"
	"strings"

	prosemirror "github.com/zweiundeins/prosemirror-go"
)

// Range is a part of a document by the editor's positions. An empty one
// (Gone) is left of words that were deleted.
type Range struct{ From, To int }

// Gone reports whether nothing is left of what the range held.
func (r Range) Gone() bool { return r.From >= r.To }

// Moved is where ranges stand after stored commits, in their order.
func Moved(ranges []Range, commits []jsontext.Value) ([]Range, error) {
	out := append([]Range(nil), ranges...)
	for _, raw := range commits {
		steps, err := schema.ParseSteps(raw)
		if err != nil {
			return nil, fmt.Errorf("documents/engine: read a stored commit: %w", err)
		}
		for _, s := range steps {
			m := s.StepMap()
			for i, r := range out {
				out[i] = r.over(m)
			}
		}
	}
	return out, nil
}

// over keeps what is typed at an edge outside the range. One that is gone
// stays so, wherever text is written later.
func (r Range) over(m *prosemirror.StepMap) Range {
	if r.Gone() {
		at := m.Map(r.From, 1)
		return Range{at, at}
	}
	from, to := m.Map(r.From, 1), m.Map(r.To, -1)
	return Range{from, max(from, to)}
}

// Words are the text in a range, with a space between blocks and for what
// is no text; "" when the range holds nothing or lies outside d.
func (d Doc) Words(r Range) string {
	if r.From < 0 || r.Gone() || r.To > d.node.Content().Size() {
		return ""
	}
	out := d.node.TextBetween(r.From, r.To, " ", func(n *prosemirror.Node) string {
		if n.Type().Name() == "mention" {
			return "<@" + n.AttrString("id") + ">"
		}
		return " "
	})
	return strings.TrimSpace(out)
}
