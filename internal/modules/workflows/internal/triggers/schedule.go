// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package triggers

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// maxPerRound bounds what one round fires of each kind; the next round
// takes the rest.
const maxPerRound = 100

// Round fires the schedules that are due and the triggers on overdue
// entries and quiet places, and posts and closes the standing forms; every api replica runs it, and each claims different rows. Each
// part goes on whatever the other met: a schedule that keeps failing never
// stops the other workflows.
func (s *Service) Round(ctx context.Context) error {
	now := s.p.Now()
	return errors.Join(s.fireDue(ctx, now), s.fireOverdue(ctx, now), s.fireQuiet(ctx, now), s.keepForms(ctx, now))
}

// fireDue fires the schedules that are due, up to maxPerRound. One that
// fails stays due for the next round, and the others fire.
func (s *Service) fireDue(ctx context.Context, now time.Time) error {
	fire := func(w workflows.Workflow, due time.Time, current bool) (time.Time, []workflows.Start, error) {
		return s.fire(ctx, w, due, current, now)
	}
	var failed []uuid.UUID
	var errs []error
	for range maxPerRound {
		id, started, err := s.p.Store.DueSchedule(ctx, now, failed, fire)
		if err != nil {
			errs = append(errs, fmt.Errorf("schedule of workflow %s: %w", id, err))
			failed = append(failed, id)
		}
		if id == (uuid.UUID{}) {
			break // none is due, or they cannot be read
		}
		for _, r := range started {
			s.runs.RecordStart(ctx, r)
		}
	}
	return errors.Join(errs...)
}

// fire is the next time of w's schedule after now and, when the time due
// is the current version's, the runs it starts: one in a channel's
// workflow's channel, one in each channel a workspace workflow's label is
// on (fireWorkspace). After downtime the missed times fire once (docs/explanation/workflows.md, "Triggers"). An owner who cannot act starts nothing.
func (s *Service) fire(ctx context.Context, w workflows.Workflow, due time.Time, current bool, now time.Time) (time.Time, []workflows.Start, error) {
	next := now.AddDate(1, 0, 0)
	prog, err := engine.Parse(w.Definition)
	if err != nil {
		return next, nil, nil //nolint:nilerr // a stored definition the engine cannot read fires nothing
	}
	if at, ok := engine.NextFire(prog.Trigger(), now); ok {
		next = at
	}
	if !current {
		return next, nil, nil
	}
	st := workflows.Started{Trigger: "schedule", TriggerKey: "schedule:" + due.UTC().Format(time.RFC3339), Data: map[string]string{
		"trigger.time": due.UTC().Format(time.RFC3339),
	}}
	if w.Workspace() {
		starts, err := s.fireWorkspace(ctx, w, st)
		return next, starts, err
	}
	if _, err := s.runs.Owner(ctx, w); err != nil {
		if runs.Refused(err) {
			return next, nil, nil // as ActsIn
		}
		return next, nil, err // the next round fires it
	}
	// The channel's runs are counted with its own limits.
	pol, err := s.runs.PolicyIn(ctx, w, w.ChannelID)
	if err != nil || w.Personal() && !pol.PersonWorkflows {
		return next, nil, err
	}
	return next, []workflows.Start{{Run: s.runs.NewRun(w, st), Limits: pol.Limits.Runs()}}, nil
}

// fireWorkspace is the run a workspace workflow's schedule starts in each
// channel its label is on and where it did not pause, each within that
// channel's limits: one run per channel, each its own job on the queue.
func (s *Service) fireWorkspace(ctx context.Context, w workflows.Workflow, st workflows.Started) ([]workflows.Start, error) {
	if s.p.Labels == nil {
		return nil, nil
	}
	places, err := s.p.Labels.Places(ctx, w.LabelID)
	if err != nil {
		return nil, err
	}
	var out []workflows.Start
	for _, channelID := range places {
		in := w.InChannel(channelID)
		if paused, err := s.p.Store.PausedIn(ctx, w.ID, channelID); err != nil || paused {
			if err != nil {
				return nil, err
			}
			continue
		}
		pol, err := s.runs.PolicyIn(ctx, in, channelID)
		if err != nil {
			return nil, err
		}
		out = append(out, workflows.Start{Run: s.runs.NewRun(in, st), Limits: pol.Limits.Runs()})
	}
	return out, nil
}
