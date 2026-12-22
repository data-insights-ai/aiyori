// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package progress is how far a run got that is not over, kept so that the
// job that goes on with it repeats nothing, and the bounds of what is
// stored of a run.
package progress

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Kept is how far a run got that is not over. The job that goes on
// with it after a deploy or a crash starts from here, so no tool that
// acted runs twice.
type Kept struct {
	RunID       uuid.UUID
	RequestedBy uuid.UUID
	// Confirmation is the decision the run last went on after; zero when
	// none.
	Confirmation uuid.UUID
	// Turns are the rounds whose tools ran. The last call of the last round
	// has no result when Began, as it was let run and nobody knows whether
	// it did, and while it waits to run as Confirmation decided.
	Turns []runs.Turn
	Began bool
	// Text is the answer so far.
	Text string
	// Usage is what the run used and its row does not hold yet.
	Usage runs.Usage
	// Paid is what paid Usage, without its Secret.
	Paid runs.Charge
	At   time.Time
}

// Undecided reports whether the last call still waits to run as the
// decision id says: the job that took it was cut off before the call.
func (p Kept) Undecided(id uuid.UUID) bool {
	return p.Confirmation == id && !p.Began && p.Unanswered()
}

// Unanswered reports whether the last call has no result.
func (p Kept) Unanswered() bool {
	if len(p.Turns) == 0 {
		return false
	}
	last := p.Turns[len(p.Turns)-1]
	return len(last.Results) < len(last.Calls)
}

// Store keeps the progress of the runs that are not over;
// internal/modules/assistant/internal/postgres implements it. FinishRun
// of a run with usage takes over the usage kept with it (runs.Runs).
type Store interface {
	// KeepProgress keeps p in place of what was kept of its run.
	KeepProgress(ctx context.Context, p Kept) error
	// Progress is what is kept of a run; assistant.ErrNotFound for nothing.
	Progress(ctx context.Context, runID uuid.UUID) (Kept, error)
	// TakeDecided marks the decided confirmation p.Confirmation taken by a
	// job, as runs.Confirmations.Take does, and keeps p's rounds with it, so
	// the decision is never without them; the usage kept of the run stays.
	// It is false when another job took the confirmation.
	TakeDecided(ctx context.Context, p Kept, by runs.Resumer) (bool, error)
	// SettleProgress is FinishRun for the usage kept of run at a time, which
	// r carries; false, and nothing done, when its row holds it already.
	SettleProgress(ctx context.Context, r runs.Run, at time.Time) (bool, error)
	// DropProgress forgets what is kept of a run, if it is still what an
	// attempt kept that went on after that confirmation (zero for none).
	DropProgress(ctx context.Context, runID, confirmation uuid.UUID) error
	// LeftProgress are the answers whose progress was last kept before a
	// time: their ReplyID, AssistantID and RequestedBy, oldest first.
	LeftProgress(ctx context.Context, before time.Time) ([]chat.AnswerJob, error)
	// PruneProgress forgets what was kept before a time.
	PruneProgress(ctx context.Context, before time.Time) error
}
