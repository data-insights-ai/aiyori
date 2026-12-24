// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Advance moves a run one step at each of its positions (the run's own
// and each open branch's), for the job workflows.advance. It reads the
// run's version, rebuilds the workflow's owner as they are now and checks
// that they still read the run's channel, claims each step (its effect
// id), acts, and stores where the run goes on; that store enqueues the
// next job while a position moved. A job that runs twice finds the steps
// claimed and acts with the same effect ids, so chat posts once. An error
// is returned only for what may pass (the database, a service down), and
// River retries.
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
	prog, steps, err := s.stepsOf(ctx, r)
	if err != nil {
		return s.unreadable(ctx, w, r, err)
	}
	owner, lost, err := s.Actor(ctx, w, r.ChannelID)
	if err != nil || lost != "" {
		return s.cannotAct(ctx, w, r, lost, err)
	}
	var pol workflows.Policy
	for _, step := range steps {
		var stop bool
		if pol, stop, err = s.beyondPolicy(ctx, w, r, step.Kind); stop {
			return err
		}
	}
	j := &job{w: w, r: r, next: r, prog: prog, dataLimit: pol.Limits.DataPerRun}
	j.next.Data = withValues(r.Data, nil)
	// However the job stops, what it opened for a run that ended
	// meanwhile is closed.
	defer s.closeOrphans(context.WithoutCancel(ctx), j)
	for _, step := range steps {
		done, err := s.actAt(ctx, j, owner, step, now)
		if done || err != nil {
			return err
		}
	}
	next := j.settle(s.p.Now())
	next.Held = holding(ctx) // the request that runs a command moves it on itself
	ev := workflows.RunEventOf(next)
	ev.Acted, ev.Notices, ev.Unconfirmed = j.acted, j.notices, j.unconfirmed
	return settled(s.move(ctx, next, j.r, j.records, ev))
}

// actAt acts at one position of the job's run. done says the job is over:
// the run moved meanwhile, or the step ended it.
func (s *Service) actAt(ctx context.Context, j *job, owner context.Context, step engine.Step, now time.Time) (bool, error) {
	if !j.next.At(step.Path) {
		// A join earlier in this job canceled its branch.
		return false, nil
	}
	claim, err := s.p.Store.ClaimStep(ctx, j.r.ID, workflows.StepRun{
		Path: step.Path, StepID: step.ID, Kind: step.Kind, State: workflows.StepRunning, EffectID: uuid.NewV7(), StartedAt: now,
	})
	if errors.Is(err, workflows.ErrConflict) || errors.Is(err, workflows.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return true, err
	}
	j.claims = append(j.claims, claim)
	out, err := s.act(ctx, act{owner: owner, w: j.w, r: j.next, prog: j.prog, step: step, claim: claim, now: now})
	if err != nil {
		return true, err
	}
	j.w = s.withAccount(ctx, j.w)
	if ended := j.apply(step, claim, out, s.p.Now()); ended != nil {
		return true, s.finish(ctx, j, *ended)
	}
	return false, nil
}

// cannotAct ends a run nothing may act for (Actor's code lost), or
// returns err, which may pass.
func (s *Service) cannotAct(ctx context.Context, w workflows.Workflow, r workflows.Run, lost string, err error) error {
	switch {
	case err != nil:
		return err
	case lost == workflows.ErrorOwnerLost:
		// The owner lost the run's channel: the account leaves it too, once it
		// closed what the run left open, which only a member may.
		if err := s.lost(ctx, w, r, nil, lost); err != nil {
			return err
		}
		if ended, err := s.p.Store.Run(ctx, r.ID); err == nil && ended.State.Ended() {
			s.closeLeft(ctx, ended)
		}
		s.LeaveIdle(ctx, w, r.ChannelID)
		return nil
	case lost == workflows.ErrorPlaceLost:
		// A workspace workflow's label came off the channel before its
		// account joined it: the run ends there, nothing pauses.
		return s.end(ctx, w, r, nil, lost)
	}
	return s.lost(ctx, w, r, nil, lost)
}

// errUnreadable is a run whose version is gone or that the engine cannot
// go on in.
var errUnreadable = errors.New("workflows: the run's version cannot be read")

// unreadable ends a run whose steps stepsOf could not read, or returns
// err, which may pass.
func (s *Service) unreadable(ctx context.Context, w workflows.Workflow, r workflows.Run, err error) error {
	if errors.Is(err, errUnreadable) {
		return s.end(ctx, w, r, nil, workflows.ErrorVersionGone)
	}
	return err
}

// stepsOf reads the run's version and the steps at its positions,
// errUnreadable when there are none to go on with.
func (s *Service) stepsOf(ctx context.Context, r workflows.Run) (engine.Program, []engine.Step, error) {
	def, err := s.p.Store.VersionOf(ctx, r.WorkflowID, r.Version)
	if errors.Is(err, workflows.ErrNotFound) {
		return engine.Program{}, nil, errUnreadable
	}
	if err != nil {
		return engine.Program{}, nil, err
	}
	prog, err := engine.Parse(def)
	if err != nil {
		return engine.Program{}, nil, errUnreadable
	}
	positions := r.Positions()
	steps := make([]engine.Step, 0, len(positions))
	for _, at := range positions {
		step, err := prog.Step(at)
		if err != nil {
			return engine.Program{}, nil, errUnreadable
		}
		steps = append(steps, step)
	}
	return prog, steps, nil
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
	// superseded cancels the run: its version's calls can no longer be
	// confirmed (outside.go).
	superseded bool
	// notices and unconfirmed go out with the step's move (a call that
	// waits to be confirmed asks its confirmer).
	notices     []notify.Request
	unconfirmed []workflows.Unconfirmed
	// hold keeps the position at the step without a time: a parallel
	// step whose branches have not joined. spawned says it started them,
	// which moves the run on.
	hold, spawned bool
	// round moves the run into the step's steps (into) while it goes on
	// itself: a repeat step's next round, whose last step returns to it.
	round bool
	// ended are the steps a join canceled, and dropped the names of the
	// run's data it no longer needs.
	ended   []workflows.StepRun
	dropped []string
	// acted is the step's effect's audit entry, recorded with the move.
	acted *audit.Entry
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
// the policy's failed runs in a row (docs/explanation/workflows.md, "Limits"). acted is the
// audit entry of what the step did before it failed.
func (s *Service) end(ctx context.Context, w workflows.Workflow, r workflows.Run, records []workflows.StepRun, code string, acted ...audit.Entry) error {
	return s.endAt(ctx, w, r, r, records, code, acted...)
}

// endAt is end of a run read as from that a job moved to at before a step
// ended it: what the job's other steps did stays, so a retry does not
// do it again.
func (s *Service) endAt(ctx context.Context, w workflows.Workflow, from, at workflows.Run, records []workflows.StepRun,
	code string, acted ...audit.Entry,
) error {
	// The failures are counted outside any lock: an admin who resumes the
	// workflow in the channel from now on wins over the pause.
	now := s.p.Now()
	if err := s.fail(ctx, w, from, at, records, code, acted...); err != nil {
		return err
	}
	pol, err := s.PolicyIn(ctx, w, w.ChannelID)
	if err != nil {
		return err
	}
	if pol.Limits.FailuresBeforePause == 0 {
		return nil // a copy, whose source never paused after failures
	}
	n, err := s.p.Store.FailedInARow(ctx, w.ID, from.ChannelID, pol.Limits.FailuresBeforePause)
	if err != nil || n < pol.Limits.FailuresBeforePause {
		return err
	}
	return s.p.Definitions.Pause(ctx, w, workflows.PauseFailures, now)
}

// lost fails the run and pauses the workflow: its owner may no longer do
// what the step needs (docs/explanation/workflows.md, "Identity": a step whose place the owner
// no longer reaches fails that run and pauses the workflow).
func (s *Service) lost(ctx context.Context, w workflows.Workflow, r workflows.Run, records []workflows.StepRun, code string) error {
	return s.lostAt(ctx, w, r, r, records, code)
}

// lostAt is lost as endAt is end.
func (s *Service) lostAt(ctx context.Context, w workflows.Workflow, from, at workflows.Run, records []workflows.StepRun,
	code string, acted ...audit.Entry,
) error {
	now := s.p.Now() // as end's
	if err := s.fail(ctx, w, from, at, records, code, acted...); err != nil {
		return err
	}
	return s.p.Definitions.Pause(ctx, w, code, now)
}

// fail ends the run as failed with code and tells the workflow's owner,
// once per code and day.
func (s *Service) fail(ctx context.Context, w workflows.Workflow, from, at workflows.Run, records []workflows.StepRun,
	code string, acted ...audit.Entry,
) error {
	now := s.p.Now()
	next := at
	next.State, next.Error, next.WaitUntil, next.UpdatedAt, next.EndedAt = workflows.RunFailed, code, time.Time{}, now, now
	ev := workflows.RunEventOf(next)
	notices, err := s.p.Definitions.ToLiving(ctx, workflows.RunFailedNotice(w, code, now))
	if err != nil {
		return err
	}
	ev.Notices = notices
	ev.Acted = acted
	if err := settled(s.move(ctx, next, from, records, ev)); err != nil {
		return fmt.Errorf("fail run: %w", err)
	}
	s.sourceFailed(ctx, w, next)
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
		s.startedEnded(ctx, next)
	}
	for _, st := range steps {
		if st.State == workflows.StepRunning {
			continue
		}
		s.m.Steps.WithLabelValues(st.Kind, string(st.State)).Inc()
		s.endCall(ctx, next, st)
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
	pol, err := s.PolicyIn(ctx, w, w.ChannelID)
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

// withAccount is w with the account a step of the job may have made for
// it, so the job's next steps post as that one rather than make another.
func (s *Service) withAccount(ctx context.Context, w workflows.Workflow) workflows.Workflow {
	if w.AccountID != (uuid.UUID{}) {
		return w
	}
	if fresh, err := s.p.Store.Workflow(ctx, w.ID); err == nil {
		w.AccountID = fresh.AccountID
	}
	return w
}

// sourceFailed keeps a failed run on the data sets the workflow fills, so
// their readers learn why nothing new came. The run has ended: an error
// here is only logged.
func (s *Service) sourceFailed(ctx context.Context, w workflows.Workflow, r workflows.Run) {
	if s.p.DataSets == nil {
		return
	}
	if err := s.p.DataSets.RunFailed(ctx, w.ID, r.CreatedAt); err != nil {
		s.p.Logger.ErrorContext(ctx, "a failed run is not on its data sets", slog.String("workflow", w.ID.String()), slog.Any("error", err))
	}
}
