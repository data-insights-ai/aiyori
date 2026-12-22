// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// searching is a model whose provider loads deferred tools itself
// (Anthropic's tool search), scripted with rounds.
func searching(rounds ...assistanttest.Round) *assistanttest.Writer {
	return &assistanttest.Writer{Pieces: []string{"Done."}, Usage: runs.Usage{Model: "claude-sonnet-5-5"}, Rounds: rounds, Search: true}
}

// finding is a round that calls find_tools.
func finding(query string) assistanttest.Round {
	return assistanttest.Round{Calls: []runs.ToolCall{{ID: "find", Name: "find_tools", Input: map[string]any{"query": query}}}}
}

// Where the provider loads deferred tools, the run offers every tool it
// may load as deferred from the first round, the same in every round and
// the next run; find_tools references what it finds, the model calls it
// by its name, and a tool it never found is refused and audited as
// itself. There is no load_tools or call_tool.
func TestToolSearchLoadsWhatFindToolsFinds(t *testing.T) {
	a := newAnswers(t)
	drive := &driveTools{person: a.adaID}
	a.modules = drive
	j := a.ask(mention(a.helper.ID)+" read the offer", uuid.UUID{})
	a.writer = searching(
		finding("file"),
		assistanttest.Round{Calls: []runs.ToolCall{
			{ID: "d", Name: "drive_read", Input: map[string]any{"fileId": "doc"}},
			{ID: "s", Name: "drive_search", Input: map[string]any{"query": "offer"}},
		}},
	)
	a.answer(j)
	a.writer.Rounds = nil
	a.answer(a.ask(mention(a.helper.ID)+" and again?", uuid.UUID{}))
	calls := a.writer.Calls()
	if len(calls) != 4 || !sameTools(t, calls) || len(drive.called) != 1 || !calls[0].ToolSearch {
		t.Fatalf("%d calls, the same tools %v, %d module calls", len(calls), sameTools(t, calls), len(drive.called))
	}
	var deferred []string
	for _, s := range calls[0].Tools {
		if s.Name == "load_tools" || s.Name == "call_tool" {
			t.Errorf("offered %s", s.Name)
		}
		if s.Deferred {
			deferred = append(deferred, s.Name)
		}
	}
	if !slices.Equal(deferred, []string{"drive_read", "drive_search"}) {
		t.Errorf("deferred %v", deferred)
	}
	found := calls[1].Turns[0].Results[0]
	if !slices.Equal(found.References, []string{"drive_read"}) || !strings.Contains(found.Content, `"loaded":["drive_read"]`) {
		t.Errorf("found %+v", found)
	}
	results := calls[2].Turns[1].Results
	if results[0].IsError || !results[1].IsError || !strings.Contains(results[1].Content, "Find it with find_tools") {
		t.Errorf("results %+v", results)
	}
	if got := a.audited(); !slices.Equal(got, []string{"find_tools:called", "drive_read:called", "drive_search:unknown"}) {
		t.Errorf("audited %v", got)
	}
}

// A writing tool found by find_tools still asks the person before it
// runs, and runs once they confirm, as it would offered from the start.
func TestAFoundWritingToolStillAsks(t *testing.T) {
	a := newAnswers(t)
	drive := &driveTools{person: a.adaID, writes: true}
	a.modules = drive
	j := a.ask(mention(a.helper.ID)+" create the minutes", uuid.UUID{})
	a.writer = searching(
		finding("create"),
		assistanttest.Round{Calls: []runs.ToolCall{{ID: "w", Name: "drive_create_file", Input: map[string]any{"name": "Minutes", "kind": "document"}}}},
	)
	a.answer(j)
	pending, err := a.decider().Confirmations(a.ada)
	if err != nil || len(pending) != 1 || pending[0].Call.Name != "drive_create_file" || len(drive.called) != 0 {
		t.Fatalf("pending %+v, %d calls: %v", pending, len(drive.called), err)
	}
	if _, err := a.decider().Decide(a.ada, pending[0].ID, pending[0].Call.Hash(), true, false, nil); err != nil {
		t.Fatal(err)
	}
	a.answer(a.rules.Resumed()[0])
	calls := a.writer.Calls()
	last := calls[len(calls)-1].Turns
	if r := last[len(last)-1].Results; len(drive.called) != 1 || len(r) != 1 || runs.ProviderCallID(r[0].CallID) != "w" || r[0].IsError || !sameTools(t, calls) {
		t.Errorf("%d calls, results %+v", len(drive.called), r)
	}
}

// With the provider's tool search, call_tool is no tool, whatever the
// model sends; and a found tool's input is checked against its schema
// here too, not only by the provider.
func TestToolSearchChecksWhatTheProviderDoes(t *testing.T) {
	a := newAnswers(t)
	drive := &driveTools{person: a.adaID, readSchema: map[string]any{
		"type": "object", "properties": map[string]any{"fileId": map[string]any{"type": "string"}}, "required": []any{"fileId"},
	}}
	a.modules = drive
	j := a.ask(mention(a.helper.ID)+" read the offer", uuid.UUID{})
	a.writer = searching(
		finding("file"),
		assistanttest.Round{Calls: []runs.ToolCall{
			dispatching("c", "drive_read", map[string]any{"fileId": "doc"}),
			{ID: "d", Name: "drive_read", Input: map[string]any{"fileId": 7}},
		}},
	)
	a.answer(j)
	calls := a.writer.Calls()
	results := calls[len(calls)-1].Turns[1].Results
	if len(drive.called) != 0 || !strings.Contains(results[0].Content, "no such tool") ||
		!strings.Contains(results[1].Content, "does not match the tool's inputSchema") {
		t.Fatalf("results %+v, %d module calls", results, len(drive.called))
	}
	if got := a.audited(); !slices.Equal(got, []string{"find_tools:called", "call_tool:unknown", "drive_read:failed"}) {
		t.Errorf("audited %v", got)
	}
}
