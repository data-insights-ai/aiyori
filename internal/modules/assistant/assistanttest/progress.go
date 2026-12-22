// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistanttest

import (
	"context"
	"encoding/json/v2"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs/progress"
)

// KeepProgress implements progress.Store; it keeps what the database
// would read back and refuses what it would.
func (r *Runs) KeepProgress(_ context.Context, p progress.Kept) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.ProgressErr; err != nil {
		return err
	}
	if err := takes(runs.Confirmation{Turns: p.Turns, Answer: p.Text}); err != nil {
		return err
	}
	raw, err := json.Marshal(p.Turns)
	if err != nil {
		return err
	}
	p.Turns = nil
	if err := json.Unmarshal(raw, &p.Turns); err != nil {
		return err
	}
	if r.progress == nil {
		r.progress = map[uuid.UUID]progress.Kept{}
	}
	r.progress[p.RunID] = p
	return nil
}

// TakeDecided implements progress.Store: ProgressErr fails it before the
// confirmation is taken, as the store's transaction does.
func (r *Runs) TakeDecided(ctx context.Context, p progress.Kept, by runs.Resumer) (bool, error) {
	r.mu.Lock()
	err, before := r.ProgressErr, r.progress[p.RunID]
	r.mu.Unlock()
	if err != nil {
		return false, err
	}
	took, err := r.Decisions.Take(ctx, p.Confirmation, by, p.At)
	if err != nil || !took {
		return false, err
	}
	p.Began, p.Usage, p.Paid = false, before.Usage, before.Paid
	return true, r.KeepProgress(ctx, p)
}

// SettleProgress implements progress.Store.
func (r *Runs) SettleProgress(ctx context.Context, run runs.Run, at time.Time) (bool, error) {
	r.mu.Lock()
	p, ok := r.progress[run.ID]
	ok = ok && p.At.Equal(at) && p.Usage.Model != ""
	if ok {
		r.settled(run.ID)
	}
	r.mu.Unlock()
	if !ok {
		return false, nil
	}
	return true, r.FinishRun(ctx, run)
}

// Progress implements progress.Store.
func (r *Runs) Progress(_ context.Context, runID uuid.UUID) (progress.Kept, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.progress[runID]
	if !ok {
		return progress.Kept{}, assistant.ErrNotFound
	}
	return p, nil
}

// DropProgress implements progress.Store.
func (r *Runs) DropProgress(_ context.Context, runID, confirmation uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.progress[runID].Confirmation == confirmation {
		delete(r.progress, runID)
	}
	return nil
}

// LeftProgress implements progress.Store.
func (r *Runs) LeftProgress(_ context.Context, before time.Time) ([]chat.AnswerJob, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var left []progress.Kept
	for id, p := range r.progress {
		if _, ok := r.runs[id]; ok && p.At.Before(before) {
			left = append(left, p)
		}
	}
	slices.SortFunc(left, func(a, b progress.Kept) int { return a.At.Compare(b.At) })
	var out []chat.AnswerJob
	for _, p := range left {
		out = append(out, chat.AnswerJob{ReplyID: p.RunID, AssistantID: r.runs[p.RunID].AssistantID, RequestedBy: p.RequestedBy})
	}
	return out, nil
}

// PruneProgress implements progress.Store.
func (r *Runs) PruneProgress(_ context.Context, before time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, p := range r.progress {
		if p.At.Before(before) {
			delete(r.progress, id)
		}
	}
	return nil
}

// settled takes over the usage kept with run id; r.mu is held.
func (r *Runs) settled(id uuid.UUID) {
	if p, ok := r.progress[id]; ok {
		p.Usage, p.Paid = runs.Usage{}, runs.Charge{}
		r.progress[id] = p
	}
}
