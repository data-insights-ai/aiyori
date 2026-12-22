// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/progress"
)

func keptProgress(t *testing.T, s Stores) {
	ctx, ada, bot := t.Context(), uuid.NewV7(), uuid.NewV7()
	r := start(t, s, run(ada, bot, runs.TriggerMention, 1))
	if _, err := s.Runs.Progress(ctx, r.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("nothing kept: %v", err)
	}
	first := runs.Turn{
		Text: "Let me see.", Calls: []runs.ToolCall{{ID: "1", Name: "react", Input: map[string]any{"emoji": "👍"}}},
		Results: []runs.ToolResult{{CallID: "1", Content: "done"}}, JudgeStreak: 2,
	}
	began := runs.Turn{Calls: []runs.ToolCall{{ID: "2", Name: "react"}}}
	p := progress.Kept{
		RunID: r.ID, RequestedBy: ada, Turns: []runs.Turn{first}, Text: "Let me see.",
		Usage: runs.Usage{Model: "m", CostUSD: 0.5, Tools: []string{"react"}}, At: at(2),
		Paid: runs.Charge{Payer: runs.PayerChannel, KeyID: uuid.NewV7(), KeyScope: runs.ScopeChannel, PersonID: ada, At: at(1)},
	}
	if err := s.Runs.KeepProgress(ctx, p); err != nil {
		t.Fatal(err)
	}
	p.Confirmation, p.Turns, p.Began, p.At = uuid.NewV7(), []runs.Turn{first, began}, true, at(3)
	if err := s.Runs.KeepProgress(ctx, p); err != nil {
		t.Fatal(err)
	}
	got := must(s.Runs.Progress(ctx, r.ID))(t)
	if got.Confirmation != p.Confirmation || got.RequestedBy != ada || !got.Began || !got.Unanswered() || got.Text != p.Text || !got.At.Equal(p.At) ||
		got.Usage.CostUSD != 0.5 || !got.Paid.At.Equal(p.Paid.At) || got.Paid.KeyID != p.Paid.KeyID || got.Paid.KeyScope != p.Paid.KeyScope ||
		got.Paid.Payer != p.Paid.Payer || got.Paid.PersonID != ada || !slices.Equal(got.Usage.Tools, p.Usage.Tools) || len(got.Turns) != 2 ||
		got.Turns[0].JudgeStreak != 2 || got.Turns[0].Results[0].Content != "done" || got.Turns[1].Calls[0].Name != "react" {
		t.Errorf("kept %+v", got)
	}
	r.State, r.Usage = chat.AnswerFailed, runs.Usage{}
	if err := s.Runs.FinishRun(ctx, r); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Runs.Progress(ctx, r.ID))(t); got.Usage.CostUSD != 0.5 {
		t.Errorf("an end without usage took it over: %+v", got)
	}
	r.Usage = p.Usage
	if err := s.Runs.FinishRun(ctx, r); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Runs.Progress(ctx, r.ID))(t); got.Usage.CostUSD != 0 || len(got.Turns) != 2 {
		t.Errorf("after the run holds its usage %+v", got)
	}
	endsOfProgress(t, s, r, p)
}

// endsOfProgress checks how p, kept of r at 3, is found and goes.
func endsOfProgress(t *testing.T, s Stores, r runs.Run, p progress.Kept) {
	ctx := t.Context()
	other := r
	other.State, other.Usage = chat.AnswerFailed, p.Usage
	if must(s.Runs.SettleProgress(ctx, other, p.At))(t) {
		t.Error("usage the run holds was settled again")
	}
	if left := must(s.Runs.LeftProgress(ctx, at(3)))(t); len(left) != 0 {
		t.Errorf("left before it was kept: %+v", left)
	}
	want := chat.AnswerJob{ReplyID: r.ID, AssistantID: r.AssistantID, RequestedBy: r.RequestedBy}
	if left := must(s.Runs.LeftProgress(ctx, at(4)))(t); len(left) != 1 || left[0] != want {
		t.Errorf("left %+v", left)
	}
	if err := s.Runs.PruneProgress(ctx, at(3)); err != nil {
		t.Fatal(err)
	}
	must(s.Runs.Progress(ctx, r.ID))(t)
	if err := s.Runs.PruneProgress(ctx, at(4)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Runs.Progress(ctx, r.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("pruned: %v", err)
	}
	if err := s.Runs.KeepProgress(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := s.Runs.DropProgress(ctx, r.ID, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	must(s.Runs.Progress(ctx, r.ID))(t) // another attempt's
	if err := s.Runs.DropProgress(ctx, r.ID, p.Confirmation); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Runs.Progress(ctx, r.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("dropped: %v", err)
	}
}
