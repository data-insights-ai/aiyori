// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package demo

import (
	"context"
	"log/slog"
	"time"
	"uuid"
)

// Sweep erases the demo visitors whose visit ended: soon after a session
// ends by sign-out or revocation, which wakes it (Wake), and on a timer
// for the sessions that expire or idle out, which nothing reports, and for
// an erasure that failed before.
type Sweep struct {
	wake   chan struct{}
	ended  EndedVisits
	eraser VisitEraser
	every  time.Duration
	logger *slog.Logger
}

// EndedVisits lists the visitors whose visit ended; identity answers it.
type EndedVisits interface {
	EndedDemoVisitors(ctx context.Context) ([]uuid.UUID, error)
}

// VisitEraser erases one visitor; compliance's erasure answers it.
type VisitEraser interface {
	EraseVisitor(ctx context.Context, userID uuid.UUID) error
}

// NewSweep erases what ended lists through eraser, every that often.
func NewSweep(ended EndedVisits, eraser VisitEraser, every time.Duration, logger *slog.Logger) *Sweep {
	return &Sweep{wake: make(chan struct{}, 1), ended: ended, eraser: eraser, every: every, logger: logger}
}

// Wake starts a round soon: a session ended (identity.SessionEnded).
func (v *Sweep) Wake() {
	select {
	case v.wake <- struct{}{}:
	default: // a round is due already
	}
}

// Run is the sweep's background task, until ctx ends.
func (v *Sweep) Run(ctx context.Context) error {
	ticker := time.NewTicker(v.every)
	defer ticker.Stop()
	for {
		v.once(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		case <-v.wake:
		}
	}
}

// once erases every ended visit; a failure is logged and tried again by
// the next round, as the visitor stays listed until it is forgotten.
func (v *Sweep) once(ctx context.Context) {
	ids, err := v.ended.EndedDemoVisitors(ctx)
	if err != nil {
		v.logger.LogAttrs(ctx, slog.LevelError, "list the ended demo visits", slog.Any("error", err))
		return
	}
	for _, id := range ids {
		if err := v.eraser.EraseVisitor(ctx, id); err != nil {
			v.logger.LogAttrs(ctx, slog.LevelError, "erase a demo visitor", slog.String("user", id.String()), slog.Any("error", err))
		}
	}
}
