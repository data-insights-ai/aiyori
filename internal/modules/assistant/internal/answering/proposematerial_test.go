// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answering

import (
	"context"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// propose_entries gets what the run read and every tool result so far,
// those of the rounds before and of this one; another tool gets none.
func TestProposeEntriesGetsWhatTheRunRead(t *testing.T) {
	read := []memory.Material{{Origin: memory.Origin{Kind: memory.OriginMessage, ID: "m"}}}
	r := &looping{Rounds: &Rounds{Read: read}, RunState: &RunState{Call: runs.Call{Turns: []runs.Turn{{
		Calls: []runs.ToolCall{{ID: "1", Name: "web_search"}}, Results: []runs.ToolResult{{CallID: "1", Content: "https://pay.example"}},
	}}}}}
	r.inRound = runs.Turn{Calls: []runs.ToolCall{{ID: "2", Name: "drive_read"}}, Results: []runs.ToolResult{{CallID: "2", Content: "<@x>"}}}
	plain := tools.Tool{Prepare: func(context.Context, *runs.ToolCall) (tools.ToolArgs, error) { return tools.ToolArgs{}, nil }}
	p, err := r.prepare(t.Context(), &runs.ToolCall{Name: tools.ProposeTool}, plain)
	if err != nil {
		t.Fatal(err)
	}
	want := append(slices.Clone(read),
		memory.Material{Origin: memory.Origin{Kind: memory.OriginToolResult}, Text: "https://pay.example"},
		memory.Material{Origin: memory.Origin{Kind: memory.OriginToolResult}, Text: "<@x>"})
	if !slices.Equal(p.Material, want) {
		t.Errorf("material %+v, want %+v", p.Material, want)
	}
	judged := plain
	judged.Material = true
	p, err = r.prepare(t.Context(), &runs.ToolCall{Name: "create_document_in_channel"}, judged)
	if err != nil || !slices.Equal(p.Material, want) {
		t.Errorf("a tool that is judged: %+v %v, want %+v", p.Material, err, want)
	}
	p, err = r.prepare(t.Context(), &runs.ToolCall{Name: "web_search"}, plain)
	if err != nil {
		t.Fatal(err)
	}
	if p.Material != nil {
		t.Errorf("another tool got %+v", p.Material)
	}
}
