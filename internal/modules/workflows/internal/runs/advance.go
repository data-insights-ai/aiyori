// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Advance moves a run one step, for the job workflows.advance. It reads
// the run's version, rebuilds the workflow's owner as they are now and
// checks that they still read the run's channel, claims the step (its
// effect id), acts, and stores where the run goes on; that store enqueues
// the next job. A job that runs twice finds the step claimed and acts
// with the same effect id, so chat posts once. An error is returned only
// for what may pass (the database, a service down), and River retries.
func (s *Service) Advance(ctx context.Context, runID uuid.UUID) error {
	r, err := s.p.Store.Run(ctx, runID)
	if errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	if err != nil || r.State != workflows.RunRunning {
		return err
	}
	w, err := s.workflowOf(ctx, r)
	if errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	now := s.p.Now()
	if !now.Before(r.Deadline) {
		return s.end(ctx, w, r, nil, workflows.ErrorTimedOut)
	}
	prog, step, err := s.stepOf(ctx, r)
	if err != nil {
		return s.end(ctx, w, r, nil, workflows.ErrorVersionGone)
	}
	owner, lost, err := s.actor(ctx, w, r.ChannelID)
	if err != nil || lost != "" {
		return s.cannotAct(ctx, w, r, lost, err)
	}
	pol, stop, err := s.beyondPolicy(ctx, w, r, step.Kind)
	if stop {
		return err
	}
	claim, err := s.p.Store.ClaimStep(ctx, r.ID, workflows.StepRun{
		Path: step.Path, StepID: step.ID, Kind: step.Kind, State: workflows.StepRunning, EffectID: uuid.NewV7(), StartedAt: now,
	})
	if errors.Is(err, workflows.ErrConflict) || errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	out, err := s.act(ctx, act{owner: owner, w: w, r: r, prog: prog, step: step, claim: claim, now: now})
	if err != nil {
		return err
	}
	return s.settle(ctx, w, r, prog, step, claim, out, pol.Limits.DataPerRun)
}

// cannotAct ends a run nothing may act for (actor's code lost), or
// returns err, which may pass.
func (s *Service) cannotAct(ctx context.Context, w workflows.Workflow, r workflows.Run, lost string, err error) error {
	switch {
	case err != nil:
		return err
	case lost == workflows.ErrorOwnerLost:
		// The owner lost the run's channel: the account leaves it too.
		s.leave(ctx, w.AccountID, r.ChannelID)
	case lost == workflows.ErrorPlaceLost:
		// A workspace workflow's label came off the channel before its
		// account joined it: the run ends there, nothing pauses.
		return s.end(ctx, w, r, nil, lost)
	}
	return s.lost(ctx, w, r, nil, lost)
}

// stepOf reads the run's version and the step at its position.
func (s *Service) stepOf(ctx context.Context, r workflows.Run) (engine.Program, engine.Step, error) {
	def, err := s.p.Store.VersionOf(ctx, r.WorkflowID, r.Version)
	if err != nil {
		return engine.Program{}, engine.Step{}, err
	}
	prog, err := engine.Parse(def)
	if err != nil {
		return engine.Program{}, engine.Step{}, err
	}
	step, err := prog.Step(r.Position)
	return prog, step, err
}

// outcome is what a step did: the values it gives, where the run goes
// (next is a path, or "" when it goes on after the step), a wait, or why
// it failed. lost is a failure because the owner may no longer do it,
// which pauses the workflow whatever the step says.
type outcome struct {
	values    map[string]string
	into      string
	waitUntil time.Time
	failed    string
	lost      bool
	// notices go out with the step's move (a call that waits to be
	// confirmed asks its confirmer).
	notices []notify.Request
	// acted is the step's effect's audit entry, recorded with the move.
	acted *audit.Entry
}

// settle stores what a step did and where the run goes on. Results that
// would take the run's data past dataLimit fail the step and its run,
// whatever the step says, and are not kept; what the step did is audited.
func (s *Service) settle(ctx context.Context, w workflows.Workflow, r workflows.Run, prog engine.Program,
	step engine.Step, claim workflows.StepRun, out outcome, dataLimit int,
) error {
	now := s.p.Now()
	next := r
	next.UpdatedAt = now
	record := claim
	if out.failed == "" && workflows.DataSize(withValues(r.Data, out.values)) > dataLimit {
		record.State, record.Error, record.EndedAt = workflows.StepFailed, workflows.ErrorDataLimit, now
		var acted []audit.Entry
		if out.acted != nil {
			acted = append(acted, *out.acted)
		}
		return s.end(ctx, w, r, &record, workflows.ErrorDataLimit, acted...)
	}
	switch {
	case out.failed != "":
		record.State, record.Error, record.EndedAt = workflows.StepFailed, out.failed, now
		onFailure, _ := step.Fields["onFailure"].(string)
		switch {
		case out.lost:
			return s.lost(ctx, w, r, &record, out.failed)
		case onFailure == "continue":
			next.Position = prog.Next(step.Path)
		case onFailure == "recover":
			next.Position = prog.Into(step.Path, "recover")
		default:
			return s.end(ctx, w, r, &record, workflows.ErrorStepFailed)
		}
	case !out.waitUntil.IsZero():
		return s.waitAs(ctx, next, r, out)
	default:
		record.State, record.EndedAt = workflows.StepSucceeded, now
		next.Data = withValues(r.Data, out.values)
		next.Position = out.into
		if next.Position == "" {
			next.Position = prog.Next(step.Path)
		}
	}
	next.WaitUntil = time.Time{}
	if next.Position == "" {
		next.State, next.EndedAt = workflows.RunSucceeded, now
	}
	ev := workflows.RunEventOf(next)
	if out.acted != nil {
		ev.Acted = []audit.Entry{*out.acted}
	}
	return settled(s.move(ctx, next, r, []workflows.StepRun{record}, ev))
}

// waitAs moves the run to wait as out says. A step that waits may keep
// what it did so far (an ask's reminder), and may ask someone (a call
// that waits to be confirmed).
func (s *Service) waitAs(ctx context.Context, next, r workflows.Run, out outcome) error {
	next.State, next.WaitUntil, next.Data = workflows.RunWaiting, out.waitUntil, withValues(r.Data, out.values)
	ev := workflows.RunEventOf(next)
	ev.Notices = out.notices
	return settled(s.move(ctx, next, r, nil, ev))
}

// withValues is data with values added, a copy.
func withValues(data, values map[string]string) map[string]string {
	out := maps.Clone(data)
	if out == nil {
		out = map[string]string{}
	}
	maps.Copy(out, values)
	return out
}

// settled is a move's error as the job sees it: a run another moved
// meanwhile (a cancel, an erasure, the round, a wake, whose own job acts
// again) or that went with its workflow is done with; River retries only
// the rest.
func settled(err error) error {
	if errors.Is(err, workflows.ErrConflict) || errors.Is(err, workflows.ErrNotFound) {
		return nil
	}
	return err
}

// end fails the run at its position, and pauses the workflow after
// the policy's failed runs in a row (ADR 0037, "Limits"). acted is the
// audit entry of what the step did before it failed.
func (s *Service) end(ctx context.Context, w workflows.Workflow, r workflows.Run, record *workflows.StepRun, code string, acted ...audit.Entry) error {
	// The failures are counted outside any lock: an admin who resumes the
	// workflow in the channel from now on wins over the pause.
	at := s.p.Now()
	if err := s.fail(ctx, w, r, record, code, acted...); err != nil {
		return err
	}
	pol, err := s.p.Definitions.ForChannel(ctx, w.ChannelID)
	if err != nil {
		return err
	}
	n, err := s.p.Store.FailedInARow(ctx, w.ID, r.ChannelID, pol.Limits.FailuresBeforePause)
	if err != nil || n < pol.Limits.FailuresBeforePause {
		return err
	}
	return s.p.Definitions.Pause(ctx, w, workflows.PauseFailures, at)
}

// lost fails the run and pauses the workflow: its owner may no longer do
// what the step needs (ADR 0037, "Identity": a step whose place the owner
// no longer reaches fails that run and pauses the workflow).
func (s *Service) lost(ctx context.Context, w workflows.Workflow, r workflows.Run, record *workflows.StepRun, code string) error {
	at := s.p.Now() // as end's
	if err := s.fail(ctx, w, r, record, code); err != nil {
		return err
	}
	return s.p.Definitions.Pause(ctx, w, code, at)
}

// fail ends the run as failed with code and tells the workflow's owner,
// once per code and day.
func (s *Service) fail(ctx context.Context, w workflows.Workflow, r workflows.Run, record *workflows.StepRun, code string, acted ...audit.Entry) error {
	now := s.p.Now()
	next := r
	next.State, next.Error, next.WaitUntil, next.UpdatedAt, next.EndedAt = workflows.RunFailed, code, time.Time{}, now, now
	var steps []workflows.StepRun
	if record != nil {
		steps = append(steps, *record)
	}
	ev := workflows.RunEventOf(next)
	ev.Notices = workflows.RunFailedNotice(w, code, now)
	ev.Acted = acted
	if err := settled(s.move(ctx, next, r, steps, ev)); err != nil {
		return fmt.Errorf("fail run: %w", err)
	}
	return nil
}

// move moves the run as the store does, and counts what ended: the run,
// and the steps it records.
func (s *Service) move(ctx context.Context, next, from workflows.Run, steps []workflows.StepRun, ev workflows.RunEvent) error {
	if err := s.p.Store.MoveRun(ctx, next, from, steps, ev); err != nil {
		return err
	}
	if next.State.Ended() {
		s.m.Ended.WithLabelValues(string(next.State)).Inc()
		s.ended(ctx, next)
	}
	for _, st := range steps {
		if st.State == workflows.StepRunning {
			continue
		}
		s.m.Steps.WithLabelValues(st.Kind, string(st.State)).Inc()
		if !st.StartedAt.IsZero() && !st.EndedAt.IsZero() {
			s.m.StepSeconds.WithLabelValues(st.Kind).Observe(st.EndedAt.Sub(st.StartedAt).Seconds())
		}
	}
	return nil
}

// beyondPolicy is the policy as it applies, and stops the run before its
// step acts when the policy no longer allows it: a step kind it leaves
// out fails the run and pauses the workflow until a manager changes it;
// data past its limit (the trigger's values, or data kept before an admin
// lowered it) fails the run, so no step acts on more than it allows.
// stop says Advance ends, with err.
func (s *Service) beyondPolicy(ctx context.Context, w workflows.Workflow, r workflows.Run, kind string) (workflows.Policy, bool, error) {
	pol, err := s.p.Definitions.ForChannel(ctx, w.ChannelID)
	switch {
	case err != nil:
		return pol, true, err
	case !pol.Allows(kind):
		return pol, true, s.lost(ctx, w, r, nil, workflows.ErrorNotAllowed)
	case workflows.DataSize(r.Data) > pol.Limits.DataPerRun:
		return pol, true, s.end(ctx, w, r, nil, workflows.ErrorDataLimit)
	}
	return pol, false, nil
}
