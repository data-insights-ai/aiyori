// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// Closer closes entries of a channel's record as the assistant in the
// context; *memory.Service is one.
type Closer interface {
	Close(ctx context.Context, in memory.Closing) ([]memory.Entry, error)
}

// CloseTool closes questions that were answered and action items that are
// done. Only an upkeep has it: elsewhere a person closes their entries.
const CloseTool = "close_entries"

var closeSpec = runs.ToolSpec{
	Name: CloseTool,
	Description: "Close open questions of the channel's record that the conversation answered, and action items it says are done. " +
		"A person may open one again. Refused where the channel only takes proposals; a person closes them there.",
	Schema: ObjectSchema(map[string]any{
		"entries": map[string]any{
			"type": "array", "minItems": 1, "maxItems": memory.MaxPerProposal,
			"items": map[string]any{"type": "string", "description": "The id of an entry of \"record\""},
		},
	}, "entries"),
}

// Closing is the close_entries tool on the channel's record for the person
// forID; it closes only the entries known, those the run was given.
func Closing(m Closer, channelID, forID uuid.UUID, known []uuid.UUID) Tool {
	return Tool{
		Spec:   closeSpec,
		Writes: true,
		Needs:  identity.ScopeMemoryWrite,
		Prepare: func(_ context.Context, c *runs.ToolCall) (ToolArgs, error) {
			ids, err := parseClosing(c.Input, known)
			return ToolArgs{Input: ids, Targets: []string{"channels/" + channelID.String()}}, err
		},
		Run: func(ctx context.Context, p ToolArgs) (ToolOutput, error) {
			ids, _ := p.Input.([]uuid.UUID)
			closed, err := m.Close(ctx, memory.Closing{ChannelID: channelID, For: forID, Entries: ids})
			if err != nil {
				return ToolOutput{}, memoryError(err)
			}
			return Plain(fmt.Sprintf("%d entries are closed now.", len(closed))), nil
		},
	}
}

// parseClosing reads the entries of c's input, each one of known.
func parseClosing(input map[string]any, known []uuid.UUID) ([]uuid.UUID, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, ErrToolInput
	}
	var in struct {
		Entries []uuid.UUID `json:"entries"`
	}
	if json.Unmarshal(raw, &in, json.RejectUnknownMembers(true)) != nil || len(in.Entries) == 0 || len(in.Entries) > memory.MaxPerProposal {
		return nil, ErrToolInput
	}
	if slices.ContainsFunc(in.Entries, func(id uuid.UUID) bool { return !slices.Contains(known, id) }) {
		return nil, refusal{"Name entries of \"record\" by their id."}
	}
	return in.Entries, nil
}
