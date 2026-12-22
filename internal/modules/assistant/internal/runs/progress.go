// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"time"
	"uuid"
)

// Progress is how far a run got that is not over. The job that goes on
// with it after a deploy or a crash starts from here, so no tool that
// acted runs twice.
type Progress struct {
	RunID       uuid.UUID
	RequestedBy uuid.UUID
	// Confirmation is the decision the run last went on after; zero when
	// none.
	Confirmation uuid.UUID
	// Turns are the rounds whose tools ran. The last call of the last round
	// has no result when Began, as it was let run and nobody knows whether
	// it did, and while it waits to run as Confirmation decided.
	Turns []Turn
	Began bool
	// Text is the answer so far.
	Text string
	// Usage is what the run used and its row does not hold yet.
	Usage Usage
	At    time.Time
}

// Undecided reports whether the last call still waits to run as the
// decision id says: the job that took it was cut off before the call.
func (p Progress) Undecided(id uuid.UUID) bool {
	return p.Confirmation == id && !p.Began && p.Unanswered()
}

// Unanswered reports whether the last call has no result.
func (p Progress) Unanswered() bool {
	if len(p.Turns) == 0 {
		return false
	}
	last := p.Turns[len(p.Turns)-1]
	return len(last.Results) < len(last.Calls)
}

// Progresses keep the progress of the runs that are not over;
// internal/modules/assistant/internal/postgres implements it. FinishRun
// takes over the usage kept with a run (Runs).
type Progresses interface {
	// KeepProgress keeps p in place of what was kept of its run.
	KeepProgress(ctx context.Context, p Progress) error
	// Progress is what is kept of a run; assistant.ErrNotFound for nothing.
	Progress(ctx context.Context, runID uuid.UUID) (Progress, error)
	// DropProgress forgets what is kept of a run, if anything.
	DropProgress(ctx context.Context, runID uuid.UUID) error
	// PruneProgress forgets what was kept before a time.
	PruneProgress(ctx context.Context, before time.Time) error
}
