// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package upkeep

import "github.com/data-insights-ai/aiyori/internal/module"

// LiveBlocks are what the upkeep brings to documents: a channel's digest,
// as getChannelDigest answers each reader.
func LiveBlocks() []module.LiveBlock {
	return []module.LiveBlock{{
		Kind: "recent", Operation: "getChannelDigest",
		Description: "What happened in a channel in the last days, as the assistant of its upkeep wrote it; no person checked it.",
		Params: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"channelId"},
			"properties": map[string]any{"channelId": map[string]any{"type": "string", "format": "uuid"}},
		},
	}}
}
