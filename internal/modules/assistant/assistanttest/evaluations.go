// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
)

// InsertEvaluation implements feedback.Store.
func (f *Feedback) InsertEvaluation(_ context.Context, e feedback.Evaluation, perHour int, ev assistant.Event) error {
	defer f.lock()()
	for _, other := range f.evaluations {
		if other.AssistantID == e.AssistantID && other.State == feedback.StateRunning {
			return assistant.ErrConflict
		}
	}
	started := 0
	for _, s := range f.starts {
		if s.by == e.StartedBy && s.at.After(e.CreatedAt.Add(-feedback.LimitWindow)) {
			started++
		}
	}
	if started >= perHour {
		return assistant.ErrRateLimited
	}
	f.starts = append(f.starts, evaluationStart{by: e.StartedBy, at: e.CreatedAt})
	e.Answers, e.StartedBy = nil, uuid.Nil()
	f.evaluations[e.ID] = e
	f.told(ev)
	return nil
}

// Evaluations implements feedback.Store.
func (f *Feedback) Evaluations(_ context.Context, assistantID, before uuid.UUID, limit int) ([]feedback.Evaluation, error) {
	defer f.lock()()
	var out []feedback.Evaluation
	for _, e := range f.evaluations {
		if e.AssistantID == assistantID && e.ID.Compare(before) < 0 {
			e.Answers = nil
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b feedback.Evaluation) int { return b.ID.Compare(a.ID) })
	return out[:min(len(out), limit)], nil
}

// Evaluation implements feedback.EvaluationStore: the answers with what
// their runs used.
func (f *Feedback) Evaluation(_ context.Context, id uuid.UUID) (feedback.Evaluation, error) {
	defer f.lock()()
	e, ok := f.evaluations[id]
	if !ok {
		return feedback.Evaluation{}, assistant.ErrNotFound
	}
	e.Answers = slices.Clone(e.Answers)
	for i, runID := range f.answerRuns[id] {
		if r, ok := f.runs.Recorded(runID); ok {
			e.Answers[i].CostUSD, e.Answers[i].InputTokens, e.Answers[i].OutputTokens = r.Usage.CostUSD, r.Usage.InputTokens, r.Usage.OutputTokens
		}
	}
	// By question and side, as the table lists them.
	slices.SortFunc(e.Answers, func(a, b feedback.Answer) int {
		return cmp.Or(cmp.Compare(a.Question, b.Question), cmp.Compare(a.Side, b.Side))
	})
	return e, nil
}

// SaveAnswer implements feedback.EvaluationStore.
func (f *Feedback) SaveAnswer(_ context.Context, evaluationID uuid.UUID, a feedback.Answer, runID uuid.UUID, ev assistant.Event) error {
	defer f.lock()()
	e, ok := f.evaluations[evaluationID]
	if !ok {
		return assistant.ErrNotFound
	}
	if slices.ContainsFunc(e.Answers, func(b feedback.Answer) bool { return b.Question == a.Question && b.Side == a.Side }) {
		return nil
	}
	e.Answers = append(e.Answers, a)
	f.evaluations[evaluationID] = e
	f.answerRuns[evaluationID] = append(f.answerRuns[evaluationID], runID)
	f.told(ev)
	return nil
}

// FinishEvaluation implements feedback.EvaluationStore.
func (f *Feedback) FinishEvaluation(_ context.Context, id uuid.UUID, state feedback.State, at time.Time, ev assistant.Event) error {
	defer f.lock()()
	e, ok := f.evaluations[id]
	if !ok || e.State != feedback.StateRunning {
		return nil
	}
	e.State, e.FinishedAt = state, &at
	f.evaluations[id] = e
	f.told(ev)
	return nil
}

// DeleteAgentEvaluation implements feedback.Store.
func (f *Feedback) DeleteAgentEvaluation(_ context.Context, id uuid.UUID, ev assistant.Event) error {
	defer f.lock()()
	if _, ok := f.evaluations[id]; !ok {
		return assistant.ErrNotFound
	}
	delete(f.evaluations, id)
	delete(f.answerRuns, id)
	f.told(ev)
	return nil
}

// Evaluations is a feedback.Queue that keeps what was enqueued, or fails
// with Err.
type Evaluations struct {
	mu  sync.Mutex
	ids []uuid.UUID
	Err error
}

// EnqueueEvaluation implements feedback.Queue.
func (q *Evaluations) EnqueueEvaluation(_ context.Context, id uuid.UUID) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.Err != nil {
		return q.Err
	}
	q.ids = append(q.ids, id)
	return nil
}

// Enqueued returns the evaluations enqueued, oldest first.
func (q *Evaluations) Enqueued() []uuid.UUID {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.Clone(q.ids)
}

var (
	_ feedback.Store    = (*Feedback)(nil)
	_ feedback.History  = (*Feedback)(nil)
	_ feedback.OpenRuns = (*Runs)(nil)
)
