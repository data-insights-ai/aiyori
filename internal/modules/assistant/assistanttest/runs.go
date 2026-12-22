// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"cmp"
	"context"
	"iter"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/progress"
)

// Runs is an in-memory assistant.Runs.
type Runs struct {
	mu   sync.Mutex
	runs map[uuid.UUID]runs.Run
	// progress is what is kept of the runs that are not over (progress.go).
	progress map[uuid.UUID]progress.Kept
	// ProgressErr, when set, fails KeepProgress.
	ProgressErr error
	// Decisions are the confirmations TakeDecided takes from.
	Decisions runs.Confirmations
	// OnFinish, when set, runs before FinishRun records anything.
	OnFinish func()
	// Starts counts StartRun calls.
	Starts int
	// StartErr, when set, fails the next StartRun.
	StartErr error
}

// NewRuns returns no runs.
func NewRuns() *Runs { return &Runs{runs: map[uuid.UUID]runs.Run{}} }

// StartRun implements assistant.Runs.
func (r *Runs) StartRun(_ context.Context, run runs.Run, perHour int) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.StartErr; err != nil {
		r.StartErr = nil
		return false, err
	}
	if _, again := r.runs[run.ID]; !again {
		hour := run.StartedAt.Add(-time.Hour)
		if r.since(run, hour) >= perHour || run.PersonPerHour > 0 && r.personSince(run.RequestedBy, hour) >= run.PersonPerHour {
			return false, nil
		}
	}
	r.Starts++
	r.runs[run.ID] = r.keep(run)
	return true, nil
}

// keep keeps the start and usage of a run started before, as the
// database does.
func (r *Runs) keep(run runs.Run) runs.Run {
	if old, ok := r.runs[run.ID]; ok {
		run.StartedAt, run.Usage = old.StartedAt, old.Usage
	}
	return run
}

// WorkflowRunCosts implements module.RunCosts.
func (r *Runs) WorkflowRunCosts(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]float64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[uuid.UUID]float64{}
	for _, run := range r.runs {
		if run.WorkflowRunID != (uuid.UUID{}) && slices.Contains(ids, run.WorkflowRunID) {
			out[run.WorkflowRunID] += run.Usage.CostUSD
		}
	}
	return out, nil
}

// FinishRun implements assistant.Runs: usage adds up.
func (r *Runs) FinishRun(_ context.Context, run runs.Run) error {
	if r.OnFinish != nil {
		r.OnFinish()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if run.Usage.Model != "" {
		r.settled(run.ID)
	}
	before := r.runs[run.ID]
	old, u := before.Usage, run.Usage
	// An attempt no key paid keeps the key of one before, and one billing
	// did not reach its side, as the store does.
	if run.KeyScope == "" {
		run.KeyID, run.KeyScope = before.KeyID, before.KeyScope
	}
	run.Provider, run.Payer = cmp.Or(run.Provider, before.Provider), cmp.Or(run.Payer, before.Payer)
	run.CompactionFailed = run.CompactionFailed || before.CompactionFailed
	run.AssistantVersion = cmp.Or(run.AssistantVersion, before.AssistantVersion)
	run.Usage = runs.Usage{
		Model: cmp.Or(u.Model, old.Model), InputTokens: old.InputTokens + u.InputTokens, OutputTokens: old.OutputTokens + u.OutputTokens,
		CacheReadTokens: old.CacheReadTokens + u.CacheReadTokens, CacheWriteTokens: old.CacheWriteTokens + u.CacheWriteTokens,
		CostUSD: old.CostUSD + u.CostUSD, CutOff: u.CutOff,
		Tools: union(old.Tools, u.Tools), Skills: union(old.Skills, u.Skills),
	}
	r.runs[run.ID] = run
	return nil
}

// EndRun implements assistant.Runs.
func (r *Runs) EndRun(_ context.Context, run runs.Run) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if old, ok := r.runs[run.ID]; ok && old.State == chat.AnswerWriting {
		old.State, old.Problem, old.FinishedAt = run.State, run.Problem, run.FinishedAt
		r.runs[run.ID] = old
	}
	return nil
}

// since counts the runs from t on that the rate of next counts: its
// channel's runs of its observe trigger, or of the event rules and
// workflows, or the runs of the person who asked, as the store does.
func (r *Runs) since(next runs.Run, t time.Time) int {
	if next.Trigger == runs.TriggerSearch {
		return r.searches(next.RequestedBy, t)
	}
	switch {
	case next.Trigger == runs.TriggerWorkflow && next.Payer == runs.PayerPersonal:
		// A person's own workflow's step counts in its person's hour.
		return r.personSince(next.RequestedBy, t)
	case next.Trigger == runs.TriggerObserve, next.Trigger == runs.TriggerObserveReply:
		n, _ := r.window(next.ChannelID, next.Trigger, t)
		return n
	case next.Trigger == runs.TriggerEventRule, next.Trigger == runs.TriggerWorkflow:
		// The channel's rules and the steps of the workflows it pays for
		// share its hour.
		channel := cmp.Or(next.BilledChannelID, next.ChannelID)
		rules, _ := r.window(channel, runs.TriggerEventRule, t)
		for _, run := range r.runs {
			if run.Trigger == runs.TriggerWorkflow && run.BilledChannelID == channel && run.StartedAt.After(t) {
				rules++
			}
		}
		return rules
	}
	return r.personSince(next.RequestedBy, t)
}

// personSince counts the runs a person requested from t on that their
// hourly limit counts.
func (r *Runs) personSince(person uuid.UUID, t time.Time) int {
	n := 0
	for _, run := range r.runs {
		if run.RequestedBy == person && !slices.Contains(unlimited, run.Trigger) && !run.StartedAt.Before(t) {
			n++
		}
	}
	return n
}

// unlimited are the triggers whose runs a person's hourly limit of
// answers does not count: evaluations and the workspace search's.
var unlimited = []runs.Trigger{runs.TriggerEvaluation, runs.TriggerEmbed, runs.TriggerSearch}

// searches counts a person's own searches through the API from t on,
// as the store does (runs_searches).
func (r *Runs) searches(person uuid.UUID, t time.Time) int {
	n := 0
	for _, run := range r.runs {
		if run.Trigger == runs.TriggerSearch && run.AssistantID == (uuid.UUID{}) && run.RequestedBy == person && !run.StartedAt.Before(t) {
			n++
		}
	}
	return n
}

// ObserveWindow implements assistant.Runs.
func (r *Runs) ObserveWindow(_ context.Context, channelID uuid.UUID, trigger runs.Trigger, since time.Time) (int, time.Time, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n, oldest := r.window(channelID, trigger, since)
	return n, oldest, nil
}

// window counts the channel's runs of trigger after t and the start of
// the oldest; t when there is none.
func (r *Runs) window(channelID uuid.UUID, trigger runs.Trigger, t time.Time) (int, time.Time) {
	n, oldest := 0, time.Time{}
	for _, run := range r.runs {
		if run.Trigger != trigger || run.ChannelID != channelID || !run.StartedAt.After(t) {
			continue
		}
		if n++; oldest.IsZero() || run.StartedAt.Before(oldest) {
			oldest = run.StartedAt
		}
	}
	if n == 0 {
		oldest = t
	}
	return n, oldest
}

// Run reads the run of a reply as the stores do; assistant.ErrNotFound
// without one.
func (r *Runs) Run(_ context.Context, id uuid.UUID) (runs.Run, error) {
	run, ok := r.Recorded(id)
	if !ok {
		return runs.Run{}, assistant.ErrNotFound
	}
	return run, nil
}

// Recorded returns the run of a reply.
func (r *Runs) Recorded(id uuid.UUID) (runs.Run, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	run, ok := r.runs[id]
	return run, ok
}

// All returns every run, oldest first.
func (r *Runs) All() []runs.Run {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := slices.Collect(maps.Values(r.runs))
	slices.SortFunc(out, func(x, y runs.Run) int { return x.ID.Compare(y.ID) })
	return out
}

// Writer is a scripted assistant.Writer: it streams Pieces, then Usage,
// or fails with Err after them. It keeps the calls it got.
type Writer struct {
	mu     sync.Mutex
	Pieces []string
	Usage  runs.Usage
	// Estimated is what Estimate answers.
	Estimated runs.Usage
	// Silent, when set, reports no usage once its context ends, as a
	// provider stopped before it said what the call used.
	Silent bool
	Err    error
	// Each runs before each piece; a test moves its clock there.
	Each func()
	// OnCall, when set, runs as each call starts: a test acts there while
	// the model writes, and an error it returns fails that call after its
	// usage.
	OnCall func(runs.Call) error
	// Rounds script the first calls: each streams its pieces, then its
	// tool calls; later calls stream Pieces.
	Rounds []Round
	// Search is what ToolSearch answers: the provider loads deferred tools.
	Search bool
	calls  []runs.Call
}

// Round is one scripted call of the model.
type Round struct {
	Pieces []string
	Calls  []runs.ToolCall
}

// Stream implements assistant.Writer.
func (w *Writer) Stream(ctx context.Context, c runs.Call) iter.Seq2[runs.Delta, error] {
	w.mu.Lock()
	round := Round{Pieces: w.Pieces}
	if n := len(w.calls); n < len(w.Rounds) {
		round = w.Rounds[n]
	}
	w.calls = append(w.calls, c)
	w.mu.Unlock()
	return func(yield func(runs.Delta, error) bool) {
		if w.refused(c, yield) {
			return
		}
		for _, p := range round.Pieces {
			if w.Each != nil {
				w.Each()
			}
			if err := ctx.Err(); err != nil {
				// A provider stopped midway reports what it used so far.
				usage := w.Usage
				if w.Silent {
					usage = runs.Usage{}
				}
				yield(runs.Delta{Usage: &usage}, err)
				return
			}
			if !yield(runs.Delta{Text: p}, nil) {
				return
			}
		}
		if !calls(yield, round.Calls) {
			return
		}
		usage := w.Usage
		yield(runs.Delta{Usage: &usage}, w.Err)
	}
}

// Estimate implements assistant.Writer: Estimated, the scripted guess.
func (w *Writer) Estimate(runs.Call, string) runs.Usage { return w.Estimated }

// ToolSearch implements assistant.Writer: Search.
func (w *Writer) ToolSearch(string, string) bool { return w.Search }

// Calls returns the calls the writer got.
func (w *Writer) Calls() []runs.Call {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]runs.Call(nil), w.calls...)
}

// all returns every run.
func (r *Runs) all() []runs.Run {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]runs.Run, 0, len(r.runs))
	for _, run := range r.runs {
		out = append(out, run)
	}
	return out
}

// CommandRun implements assistant.CommandRuns.
func (r *Runs) CommandRun(_ context.Context, id uuid.UUID) (runs.Run, error) {
	run, ok := r.Recorded(id)
	if !ok {
		return runs.Run{}, assistant.ErrNotFound
	}
	return run, nil
}

// OpenCommandRuns implements assistant.CommandRuns.
func (r *Runs) OpenCommandRuns(_ context.Context, before time.Time) ([]uuid.UUID, error) {
	return r.open(runs.TriggerCommand, before), nil
}

// OpenEvaluationRuns implements feedback.OpenRuns.
func (r *Runs) OpenEvaluationRuns(_ context.Context, before time.Time) ([]uuid.UUID, error) {
	return r.open(runs.TriggerEvaluation, before), nil
}

// open lists the runs of a trigger still writing that started before.
func (r *Runs) open(t runs.Trigger, before time.Time) []uuid.UUID {
	var out []uuid.UUID
	for _, run := range r.All() {
		if run.Trigger == t && run.State == chat.AnswerWriting && run.StartedAt.Before(before) {
			out = append(out, run.ID)
		}
	}
	return out
}

// calls yields each scripted tool call; false when the reader stopped.
func calls(yield func(runs.Delta, error) bool, list []runs.ToolCall) bool {
	for _, c := range list {
		if !yield(runs.Delta{Call: &c}, nil) {
			return false
		}
	}
	return true
}

// refused runs OnCall and fails the call, after its usage, when it says so.
func (w *Writer) refused(c runs.Call, yield func(runs.Delta, error) bool) bool {
	if w.OnCall == nil {
		return false
	}
	err := w.OnCall(c)
	if err != nil {
		usage := w.Usage
		yield(runs.Delta{Usage: &usage}, err)
	}
	return err != nil
}

// union is a and the names of b it lacks, as the store merges them.
func union(a, b []string) []string {
	out := slices.Clone(a)
	for _, name := range b {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}
