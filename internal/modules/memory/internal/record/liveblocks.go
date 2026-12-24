// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record

import (
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// LiveBlocks are what the record brings to documents: a channel's entries,
// as listChannelEntries answers each reader.
func LiveBlocks() []module.LiveBlock {
	return []module.LiveBlock{{
		Kind: "entries", Operation: "listChannelEntries",
		Description: "The decisions, open questions or action items of a channel's record: those in effect, or with a state the proposed or confirmed ones.",
		Params: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"channelId"},
			"properties": map[string]any{
				"channelId": map[string]any{"type": "string", "format": "uuid"},
				"kind":      map[string]any{"enum": []any{memory.KindDecision, memory.KindQuestion, memory.KindActionItem}},
				"state":     map[string]any{"enum": []any{memory.StateProposed, memory.StateConfirmed}},
				"open":      map[string]any{"type": "boolean", "description": "Leaves out answered questions and done action items."},
			},
		},
	}}
}
