// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"log/slog"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// maxPerRound bounds what one round does of each kind; the next round
// takes the rest.
const maxPerRound = 100

// Round wakes the runs whose wait ended, ends the runs past their
// deadline and gives a running run whose job is gone a new one; every api
// replica runs it, and each claims different rows.
func (s *Service) Round(ctx context.Context) error {
	now := s.p.Now()
	// Each part goes on whatever another met: a run that keeps failing
	// never stops the others.
	_, waking := s.p.Store.WakeRuns(ctx, now, maxPerRound)
	overdue := s.endOverdue(ctx, now)
	_, idle := s.p.Store.RequeueIdle(ctx, now.Add(-idleAfter), maxPerRound)
	err := errors.Join(waking, overdue, idle, s.cancelAbandoned(ctx, uuid.UUID{}, now))
	s.measure(ctx, now)
	return err
}

// idleAfter is how long a running run may go unmoved before the round
// enqueues its job again: one step's job ends within jobs.Timeout, so a
// run idle longer has none, or one River waits to retry; a second job
// beside that one does no harm, and later rounds add no third.
const idleAfter = 15 * time.Minute

// endOverdue fails as timedOut the runs past their deadline, queued,
// running or waiting alike (docs/explanation/workflows.md, "Limits"): a run whose job River
// gave up on, or that waits in the queue, ends too. A run another
// replica moved meanwhile is left to it.
func (s *Service) endOverdue(ctx context.Context, now time.Time) error {
	overdue, err := s.p.Store.OverdueRuns(ctx, now, maxPerRound)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range overdue {
		w, err := s.workflowOf(ctx, r)
		if errors.Is(err, workflows.ErrNotFound) {
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, s.end(ctx, w, r, nil, workflows.ErrorTimedOut))
	}
	return errors.Join(errs...)
}

// measure sets the gauges of the runs not ended. It comes last and fails
// no round: a query for metrics must not stop runs and schedules. A
// failure is logged and counted, and the gauges keep their last values.
func (s *Service) measure(ctx context.Context, now time.Time) {
	open, oldest, err := s.p.Store.OpenRuns(ctx)
	if err != nil {
		s.m.MeasureFailures.Inc()
		s.p.Logger.LogAttrs(ctx, slog.LevelWarn, "workflows: the runs not ended could not be counted", slog.Any("error", err))
		return
	}
	for _, st := range []workflows.RunState{workflows.RunQueued, workflows.RunRunning, workflows.RunWaiting} {
		s.m.Open.WithLabelValues(string(st)).Set(float64(open[st]))
	}
	idle := 0.0
	if !oldest.IsZero() {
		idle = now.Sub(oldest).Seconds()
	}
	s.m.Idle.Set(idle)
}
