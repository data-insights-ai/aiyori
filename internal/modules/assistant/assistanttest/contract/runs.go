// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/commands"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/progress"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// Runs are the ports that keep the assistants' runs.
type Runs interface {
	commands.CommandRuns
	sandbox.RunHistory
	feedback.OpenRuns
	progress.Store
	module.RunCosts
	Run(ctx context.Context, id uuid.UUID) (runs.Run, error)
}

// runsCases are what the runs' store holds of the assistants' runs.
var runsCases = cases{
	{"a run starts within its hourly rate, once, and is read back", startedRuns},
	{"a finished run adds its usage and keeps what the attempt left empty", finishedRuns},
	{"a run's progress is kept until it is dropped, its usage until the run holds it", keptProgress},
	{"an observe trigger's runs are counted per channel", observeWindows},
	{"a workflow's step shares the channel's hour with the event rules", workflowRuns},
	{"a workflow run's steps' costs are summed by the workflow run", workflowRunCosts},
	{"open command and evaluation runs are listed oldest first", openRuns},
	{"a person's runs are listed newest first and forgotten", runHistory},
	{"a run a legal hold keeps names who asked through erasure and retention", heldRunHistory},
	{"the runs of erased accounts name nobody once no hold keeps them", erasedRequesters},
}

// run is a writing run of trigger that ada asked bot for at minute, not
// yet started: in a channel unless an evaluation, on a message unless one
// of the triggers without one.
func run(ada, bot uuid.UUID, trigger runs.Trigger, minute int) runs.Run {
	r := runs.Run{ID: uuid.NewV7(), AssistantID: bot, ChannelID: uuid.NewV7(), MessageID: uuid.NewV7(), RequestedBy: ada,
		Trigger: trigger, Payer: runs.PayerOrganization, State: chat.AnswerWriting, StartedAt: at(minute)}
	switch trigger {
	case runs.TriggerEvaluation:
		r.ChannelID, r.MessageID = uuid.UUID{}, uuid.UUID{}
	case runs.TriggerCommand, runs.TriggerEmbed, runs.TriggerSearch:
		r.MessageID = uuid.UUID{}
	}
	return r
}

// start starts r, failing the test unless it started.
func start(t *testing.T, s Stores, r runs.Run) runs.Run {
	t.Helper()
	if !must(s.Runs.StartRun(t.Context(), r, 100))(t) {
		t.Fatalf("run %v did not start", r.ID)
	}
	return r
}

func startedRuns(t *testing.T, s Stores) {
	ctx, ada, bot := t.Context(), uuid.NewV7(), uuid.NewV7()
	first := run(ada, bot, runs.TriggerMention, 1)
	if !must(s.Runs.StartRun(ctx, first, 2))(t) || !must(s.Runs.StartRun(ctx, run(ada, bot, runs.TriggerCommand, 2), 2))(t) {
		t.Fatal("two runs within a rate of two")
	}
	if must(s.Runs.StartRun(ctx, run(ada, bot, runs.TriggerMention, 3), 2))(t) {
		t.Error("a third run within the hour")
	}
	if !must(s.Runs.StartRun(ctx, run(ada, bot, runs.TriggerMention, 62), 2))(t) {
		t.Error("a run an hour after the first two")
	}
	if !must(s.Runs.StartRun(ctx, run(uuid.NewV7(), bot, runs.TriggerMention, 3), 2))(t) {
		t.Error("another person's run")
	}
	retried := first
	retried.StartedAt = at(4)
	if !must(s.Runs.StartRun(ctx, retried, 0))(t) {
		t.Error("a retried run does not run again")
	}
	got := must(s.Runs.Run(ctx, first.ID))(t)
	if got.AssistantID != bot || got.RequestedBy != ada || got.Trigger != runs.TriggerMention || got.Payer != runs.PayerOrganization ||
		got.ChannelID != first.ChannelID || got.MessageID != first.MessageID || !got.StartedAt.Equal(at(1)) || got.FinishedAt != nil {
		t.Errorf("the run, its first start kept: %+v", got)
	}
	if _, err := s.Runs.Run(ctx, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an unknown run: %v", err)
	}
}

func finishedRuns(t *testing.T, s Stores) {
	ctx, ada, bot := t.Context(), uuid.NewV7(), uuid.NewV7()
	r := start(t, s, run(ada, bot, runs.TriggerMention, 1))
	key := uuid.NewV7()
	done := at(2)
	first := r
	first.State, first.FinishedAt, first.AssistantVersion = chat.AnswerFailed, &done, 3
	first.KeyID, first.KeyScope, first.Provider = key, runs.ScopePerson, "anthropic"
	first.Problem = chat.ProblemDisabled
	first.Usage = runs.Usage{Model: "claude", InputTokens: 10, OutputTokens: 5, CacheReadTokens: 2, CacheWriteTokens: 1, CostUSD: 0.5}
	if err := s.Runs.FinishRun(ctx, first); err != nil {
		t.Fatal(err)
	}
	again := r
	again.State, again.FinishedAt = chat.AnswerDone, &done
	again.Usage = runs.Usage{InputTokens: 1, OutputTokens: 1, CostUSD: 0.25}
	if err := s.Runs.FinishRun(ctx, again); err != nil {
		t.Fatal(err)
	}
	got := must(s.Runs.Run(ctx, r.ID))(t)
	u := got.Usage
	if got.State != chat.AnswerDone || got.Problem != "" || got.FinishedAt == nil || !got.FinishedAt.Equal(done) {
		t.Errorf("finished: %+v", got)
	}
	if u.Model != "claude" || u.InputTokens != 11 || u.OutputTokens != 6 || u.CacheReadTokens != 2 || u.CacheWriteTokens != 1 || u.CostUSD != 0.75 {
		t.Errorf("the usage adds up: %+v", u)
	}
	if got.KeyID != key || got.KeyScope != runs.ScopePerson || got.Provider != "anthropic" ||
		got.Payer != runs.PayerOrganization || got.AssistantVersion != 3 {
		t.Errorf("an attempt no key paid keeps the key, provider and version before: %+v", got)
	}
}

func observeWindows(t *testing.T, s Stores) {
	ctx, ada, bot := t.Context(), uuid.NewV7(), uuid.NewV7()
	channel := uuid.NewV7()
	// The observer asks for its own runs (docs/explanation/assistants.md).
	observe := func(trigger runs.Trigger, minute int) runs.Run {
		r := run(bot, bot, trigger, minute)
		r.ChannelID = channel
		return r
	}
	start(t, s, observe(runs.TriggerObserve, 2))
	start(t, s, observe(runs.TriggerObserve, 3))
	start(t, s, observe(runs.TriggerObserveReply, 4))
	start(t, s, run(bot, bot, runs.TriggerObserve, 4))
	if n, oldest, err := s.Runs.ObserveWindow(ctx, channel, runs.TriggerObserve, at(1)); err != nil || n != 2 || !oldest.Equal(at(2)) {
		t.Errorf("observe runs after minute 1: %d, %v, %v", n, oldest, err)
	}
	if n, _, err := s.Runs.ObserveWindow(ctx, channel, runs.TriggerObserve, at(2)); err != nil || n != 1 {
		t.Errorf("observe runs after minute 2: %d, %v", n, err)
	}
	if n, oldest, err := s.Runs.ObserveWindow(ctx, channel, runs.TriggerObserve, at(9)); err != nil || n != 0 || !oldest.Equal(at(9)) {
		t.Errorf("none after minute 9, the oldest is since: %d, %v, %v", n, oldest, err)
	}
	if started := must(s.Runs.StartRun(ctx, observe(runs.TriggerObserve, 5), 2))(t); started {
		t.Error("a third observe run of the channel within the hour")
	}
	if started := must(s.Runs.StartRun(ctx, observe(runs.TriggerObserve, 5), 3))(t); !started {
		t.Error("an observe run counts only its channel's, not the observer's other runs")
	}
	if started := must(s.Runs.StartRun(ctx, run(ada, bot, runs.TriggerMention, 5), 1))(t); !started {
		t.Error("the observer's runs count in a person's hour")
	}
}

func openRuns(t *testing.T, s Stores) {
	ctx, ada, bot := t.Context(), uuid.NewV7(), uuid.NewV7()
	command, later := start(t, s, run(ada, bot, runs.TriggerCommand, 1)), start(t, s, run(ada, bot, runs.TriggerCommand, 3))
	finished := start(t, s, run(ada, bot, runs.TriggerCommand, 2))
	evaluation := start(t, s, run(ada, bot, runs.TriggerEvaluation, 2))
	start(t, s, run(ada, bot, runs.TriggerMention, 1))
	done := at(4)
	finished.State, finished.FinishedAt = chat.AnswerDone, &done
	if err := s.Runs.FinishRun(ctx, finished); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Runs.OpenCommandRuns(ctx, at(5)))(t); !slices.Equal(got, []uuid.UUID{command.ID, later.ID}) {
		t.Errorf("open command runs: %v", got)
	}
	if got := must(s.Runs.OpenCommandRuns(ctx, at(2)))(t); !slices.Equal(got, []uuid.UUID{command.ID}) {
		t.Errorf("open command runs before minute 2: %v", got)
	}
	if got := must(s.Runs.OpenEvaluationRuns(ctx, at(5)))(t); !slices.Equal(got, []uuid.UUID{evaluation.ID}) {
		t.Errorf("open evaluation runs: %v", got)
	}
	if got, err := s.Runs.CommandRun(ctx, command.ID); err != nil || got.ID != command.ID || got.Trigger != runs.TriggerCommand {
		t.Errorf("a command's run: %+v, %v", got, err)
	}
	if _, err := s.Runs.CommandRun(ctx, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an unknown command run: %v", err)
	}
}

func runHistory(t *testing.T, s Stores) {
	ctx, ada, bob, bot := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	first, second := start(t, s, run(ada, bot, runs.TriggerMention, 1)), start(t, s, run(ada, bot, runs.TriggerMention, 2))
	third := start(t, s, run(ada, bot, runs.TriggerCommand, 3))
	old := start(t, s, run(bob, bot, runs.TriggerMention, 1))
	start(t, s, run(bob, bot, runs.TriggerMention, 30))
	if got := runIDs(must(s.Runs.RunsByRequester(ctx, ada, uuid.Max(), 10))(t)); !slices.Equal(got, []uuid.UUID{third.ID, second.ID, first.ID}) {
		t.Errorf("ada's runs, newest first: %v", got)
	}
	if got := runIDs(must(s.Runs.RunsByRequester(ctx, ada, third.ID, 1))(t)); !slices.Equal(got, []uuid.UUID{second.ID}) {
		t.Errorf("one older than the third: %v", got)
	}
	n, kept := must2(s.Runs.ForgetRequester(ctx, ada, noHolds))(t)
	if n != 3 || kept != 0 {
		t.Errorf("ada's runs forgotten: %d, kept %d", n, kept)
	}
	if got := must(s.Runs.RunsByRequester(ctx, ada, uuid.Max(), 10))(t); len(got) != 0 {
		t.Errorf("ada's runs after: %v", runIDs(got))
	}
	if got := must(s.Runs.Run(ctx, first.ID))(t); got.RequestedBy != (uuid.UUID{}) {
		t.Errorf("a forgotten run names nobody: %+v", got)
	}
	if n := must(s.Runs.ForgetRequestersBefore(ctx, at(10), noHolds, 10))(t); n != 1 {
		t.Errorf("forgotten before minute 10: %d", n)
	}
	if got := must(s.Runs.Run(ctx, old.ID))(t); got.RequestedBy != (uuid.UUID{}) {
		t.Errorf("bob's old run names nobody: %+v", got)
	}
	if got := must(s.Runs.RunsByRequester(ctx, bob, uuid.Max(), 10))(t); len(got) != 1 {
		t.Errorf("bob's recent run stays his: %v", runIDs(got))
	}
}

func runIDs(rs []runs.Run) []uuid.UUID {
	out := make([]uuid.UUID, len(rs))
	for i, r := range rs {
		out[i] = r.ID
	}
	return out
}

// noHolds is a sandbox.Holds with no hold in force.
func noHolds(context.Context) (records.HeldScope, error) {
	return records.HeldScope{Channels: []uuid.UUID{}, Custodians: []uuid.UUID{}}, nil
}

// heldRunHistory: the runs in a held channel and those of a custodian keep
// who asked through the erasure, which counts them as kept, and through
// retention; a run of no channel (an evaluation's) no channel holds.
func heldRunHistory(t *testing.T, s Stores) {
	ctx, ada, custodian, bot, channel := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	inHeld := run(ada, bot, runs.TriggerMention, 1)
	inHeld.ChannelID = channel
	start(t, s, inHeld)
	elsewhere := start(t, s, run(ada, bot, runs.TriggerMention, 1))
	evaluation := start(t, s, run(ada, bot, runs.TriggerEvaluation, 1))
	ofCustodian := start(t, s, run(custodian, bot, runs.TriggerMention, 1))
	unheld := start(t, s, run(uuid.NewV7(), bot, runs.TriggerMention, 1))
	held := func(context.Context) (records.HeldScope, error) {
		return records.HeldScope{Channels: []uuid.UUID{channel}, Custodians: []uuid.UUID{custodian}}, nil
	}

	n, kept := must2(s.Runs.ForgetRequester(ctx, ada, held))(t)
	if n != 2 || kept != 1 {
		t.Errorf("ada's runs forgotten %d, kept %d; want 2 and the held channel's", n, kept)
	}
	n, kept = must2(s.Runs.ForgetRequester(ctx, custodian, held))(t)
	if n != 0 || kept != 1 {
		t.Errorf("the custodian's runs forgotten %d, kept %d", n, kept)
	}
	n = must(s.Runs.ForgetRequestersBefore(ctx, at(10), held, 10))(t)
	if n != 1 {
		t.Errorf("forgotten before minute 10: %d; want only the unheld run", n)
	}
	for _, want := range []runs.Run{inHeld, ofCustodian} {
		got := must(s.Runs.Run(ctx, want.ID))(t)
		if got.RequestedBy != want.RequestedBy {
			t.Errorf("a held run names %v, want %v", got.RequestedBy, want.RequestedBy)
		}
	}
	for _, id := range []uuid.UUID{elsewhere.ID, evaluation.ID, unheld.ID} {
		got := must(s.Runs.Run(ctx, id))(t)
		if got.RequestedBy != (uuid.UUID{}) {
			t.Errorf("an unheld run names %v", got.RequestedBy)
		}
	}
	n = must(s.Runs.ForgetRequestersBefore(ctx, at(10), noHolds, 10))(t)
	if n != 2 {
		t.Errorf("forgotten once released: %d", n)
	}
}

// erasedRequesters: the requesters are listed by id after a cursor; the
// runs of erased accounts a hold keeps keep who asked until it is
// released, then name nobody.
func erasedRequesters(t *testing.T, s Stores) {
	ctx, ada, bob, bot, channel := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	inHeld := run(ada, bot, runs.TriggerMention, 1)
	inHeld.ChannelID = channel
	start(t, s, inHeld)
	start(t, s, run(bob, bot, runs.TriggerMention, 1))
	want := []uuid.UUID{ada, bob}
	slices.SortFunc(want, uuid.UUID.Compare)
	got := must(s.Runs.Requesters(ctx, uuid.UUID{}, 10))(t)
	if !slices.Equal(got, want) {
		t.Errorf("requesters %v, want %v", got, want)
	}
	got = must(s.Runs.Requesters(ctx, want[0], 10))(t)
	if !slices.Equal(got, want[1:]) {
		t.Errorf("requesters after the first %v", got)
	}
	held := func(context.Context) (records.HeldScope, error) {
		return records.HeldScope{Channels: []uuid.UUID{channel}, Custodians: []uuid.UUID{}}, nil
	}
	n := must(s.Runs.ForgetErased(ctx, []uuid.UUID{ada}, held))(t)
	if n != 0 {
		t.Errorf("forgot %d runs a hold keeps", n)
	}
	n = must(s.Runs.ForgetErased(ctx, []uuid.UUID{ada}, noHolds))(t)
	if n != 1 {
		t.Errorf("forgot %d once released, want ada's run", n)
	}
	got = must(s.Runs.Requesters(ctx, uuid.UUID{}, 10))(t)
	if !slices.Equal(got, []uuid.UUID{bob}) {
		t.Errorf("requesters after the sweep %v", got)
	}
}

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
		got.Usage.CostUSD != 0.5 || !slices.Equal(got.Usage.Tools, p.Usage.Tools) || len(got.Turns) != 2 ||
		got.Turns[0].JudgeStreak != 2 || got.Turns[0].Results[0].Content != "done" || got.Turns[1].Calls[0].Name != "react" {
		t.Errorf("kept %+v", got)
	}
	r.State, r.Usage = chat.AnswerFailed, p.Usage
	if err := s.Runs.FinishRun(ctx, r); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Runs.Progress(ctx, r.ID))(t); got.Usage.CostUSD != 0 || len(got.Turns) != 2 {
		t.Errorf("after the run holds its usage %+v", got)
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
	if err := s.Runs.DropProgress(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Runs.Progress(ctx, r.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("dropped: %v", err)
	}
}
