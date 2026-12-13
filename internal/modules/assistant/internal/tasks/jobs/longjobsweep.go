// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"errors"
	"time"
	"uuid"
)

// OrphanedLongJobs is what the long-job sweep needs of assistant.LongJobs:
// the long jobs kept since before a time, each with the reply that shows
// it, and how to end one.
type OrphanedLongJobs interface {
	LongJobsBefore(ctx context.Context, before time.Time) (map[uuid.UUID]uuid.UUID, error)
	Abandon(ctx context.Context, id uuid.UUID) error
}

// Live reports which of the replies a job still works on or will; the
// answers' queue answers it (answering/jobs).
type Live interface {
	Live(ctx context.Context, replyIDs []uuid.UUID) (map[uuid.UUID]bool, error)
}

// LongJobSweeper ends the long jobs whose River job is gone: lost with a
// database restored from a backup, or never inserted when the queue
// failed after the row was kept. Each is abandoned: its MCP task is
// canceled, its answer closed and its row removed, also one someone
// canceled that no job would end any more. After is the grace a job
// that was just kept has to be inserted.
type LongJobSweeper struct {
	Jobs  OrphanedLongJobs
	Live  Live
	After time.Duration
	Now   func() time.Time
}

// Sweep ends the orphaned long jobs it finds and returns how many.
func (s LongJobSweeper) Sweep(ctx context.Context) (int, error) {
	kept, err := s.Jobs.LongJobsBefore(ctx, s.Now().Add(-s.After))
	if err != nil || len(kept) == 0 {
		return 0, err
	}
	replies := make([]uuid.UUID, 0, len(kept))
	for _, reply := range kept {
		replies = append(replies, reply)
	}
	live, err := s.Live.Live(ctx, replies)
	if err != nil {
		return 0, err
	}
	ended := 0
	var errs []error
	for id, reply := range kept {
		if live[reply] {
			continue
		}
		if err := s.Jobs.Abandon(ctx, id); err != nil {
			errs = append(errs, err)
			continue
		}
		ended++
	}
	return ended, errors.Join(errs...)
}
