// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"encoding/json/v2"
	"fmt"
)

// Section is a heading of a new document and what stands under it: a live
// block of Kind, or an empty paragraph to write in.
type Section struct {
	Heading string
	Kind    string
	Params  map[string]any
}

// Layout is a new document of sections.
func Layout(sections []Section) (Doc, error) {
	type tree = map[string]any
	blocks := make([]any, 0, 2*len(sections))
	for _, s := range sections {
		under := tree{"type": "paragraph"}
		if s.Kind != "" {
			under = tree{"type": liveBlock, "attrs": tree{"kind": s.Kind, "params": s.Params}}
		}
		blocks = append(blocks, tree{"type": "heading", "attrs": tree{"level": 2}, "content": []any{tree{"type": "text", "text": s.Heading}}}, under)
	}
	raw, err := json.Marshal(tree{"type": "doc", "content": blocks}, json.Deterministic(true))
	if err != nil {
		return Doc{}, fmt.Errorf("documents/engine: write a layout: %w", err)
	}
	return Read(raw)
}
