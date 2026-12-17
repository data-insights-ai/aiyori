// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// proposals records what propose_entries hands the record.
type proposals struct{ got []memory.Proposal }

func (p *proposals) Propose(_ context.Context, in memory.Proposal) ([]memory.Entry, error) {
	p.got = append(p.got, in)
	return []memory.Entry{{}}, nil
}

func (*proposals) Remembered(context.Context, uuid.UUID) ([]memory.Entry, error) { return nil, nil }

func (*proposals) NotesFor(context.Context, uuid.UUID, uuid.UUID) ([]memory.Note, error) {
	return nil, nil
}

// The tool results of a run's rounds are material no person wrote, each
// named by its tool, a file by its name.
func TestAToolsResultIsMaterialNamedByItsTool(t *testing.T) {
	turns := []runs.Turn{{
		Calls: []runs.ToolCall{{ID: "1", Name: "web_search"}, {ID: "2", Name: "drive_read"}},
		Results: []runs.ToolResult{
			{CallID: "1", Content: "see https://pay.example"},
			{CallID: "2", Content: "ask <@x>", Read: []module.ToolSource{{Name: "notes.txt", Link: "https://drive.example/f"}}},
		},
	}}
	got := ResultsRead(turns)
	want := []memory.Material{
		{Origin: memory.Origin{Kind: memory.OriginToolResult, Name: "web_search"}, Text: "see https://pay.example"},
		{Origin: memory.Origin{Kind: memory.OriginFile, ID: "https://drive.example/f", Name: "notes.txt"}, Text: "ask <@x>"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("material %+v, want %+v", got, want)
	}
}

// propose_entries hands the record the run's material with its entries.
func TestProposingHandsTheRunsMaterial(t *testing.T) {
	p := &proposals{}
	channel := uuid.NewV7()
	tool := Proposing(p, nil, nil, ProposingFor{ChannelID: channel},
		func(context.Context, uuid.UUID) (chat.MessageView, error) { return chat.MessageView{}, nil })
	material := []memory.Material{{Origin: memory.Origin{Kind: memory.OriginToolResult, Name: "web_search"}, Text: "x"}}
	if _, err := tool.Run(t.Context(), ToolArgs{entries: []memory.NewEntry{{Kind: memory.KindDecision}}, Material: material}); err != nil {
		t.Fatal(err)
	}
	if len(p.got) != 1 || !slices.Equal(p.got[0].Material, material) {
		t.Errorf("proposals %+v", p.got)
	}
}
