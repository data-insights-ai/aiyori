// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/engine"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// job is one move of a run: the run as read and as it goes on, the steps
// it recorded and what they did.
type job struct {
	w         workflows.Workflow
	r, next   workflows.Run
	prog      engine.Program
	dataLimit int
	records   []workflows.StepRun
	acted     []audit.Entry
	// notices and unconfirmed go out with the move (a call that waits to
	// be confirmed asks its confirmer).
	notices     []notify.Request
	unconfirmed []workflows.Unconfirmed
	// claims are the steps this job acted at, with their effect ids.
	claims    []workflows.StepRun
	moved     bool
	waitUntil time.Time
}

// ending is how a step ends its run: failed with code, pausing the
// workflow when lost, or canceled.
type ending struct {
	code     string
	lost     bool
	canceled bool
}

// apply takes what the step at one position did into the move. Results
// that would take the run's data past the limit fail the step and its
// run, whatever the step says, and are not kept; a failure the step does
// not go on from ends the run.
func (j *job) apply(step engine.Step, claim workflows.StepRun, out outcome, now time.Time) *ending {
	j.nameThose(out.values)
	record := claim
	if out.acted != nil {
		j.acted = append(j.acted, *out.acted)
	}
	j.notices = append(j.notices, out.notices...)
	j.unconfirmed = append(j.unconfirmed, out.unconfirmed...)
	if out.failed == "" && workflows.DataSize(withValues(j.next.Data, out.values)) > j.dataLimit {
		record.State, record.Error, record.EndedAt = workflows.StepFailed, workflows.ErrorDataLimit, now
		j.records = append(j.records, record)
		return &ending{code: workflows.ErrorDataLimit}
	}
	j.records = append(j.records, out.ended...)
	for _, key := range out.dropped {
		delete(j.next.Data, key)
	}
	switch {
	case out.superseded:
		record.State, record.EndedAt = workflows.StepSkipped, now
		j.records = append(j.records, record)
		return &ending{canceled: true}
	case out.failed != "":
		record.State, record.Error, record.EndedAt = workflows.StepFailed, out.failed, now
		return j.failed(step, record, out)
	case out.hold || !out.waitUntil.IsZero():
		// A step that waits may keep what it did so far (an ask's reminder).
		maps.Copy(j.next.Data, out.values)
		j.moved = j.moved || out.spawned
		j.waitFor(out.waitUntil)
	case out.round:
		maps.Copy(j.next.Data, out.values)
		j.goTo(step.Path, out.into)
	default:
		record.State, record.EndedAt = workflows.StepSucceeded, now
		j.records = append(j.records, record)
		maps.Copy(j.next.Data, out.values)
		to := out.into
		if to == "" {
			to = j.prog.Next(step.Path)
		}
		j.goTo(step.Path, to)
	}
	return nil
}

// waitFor has the run wait until at the latest; zero names no time.
func (j *job) waitFor(at time.Time) {
	if !at.IsZero() && (j.waitUntil.IsZero() || at.Before(j.waitUntil)) {
		j.waitUntil = at
	}
}

// nameThose adds the people among a step's results to them, by a name an
// erasure and an export find (workflows.Names).
func (j *job) nameThose(values map[string]string) {
	if len(values) == 0 {
		return
	}
	types := definition.TypesOf(j.prog.TriggerKind(), j.prog.StepKinds())
	var people []string
	for name, v := range values {
		if types[name] == definition.ValuePerson && v != "" {
			people = append(people, v)
		}
	}
	workflows.Names(values, people...)
}

// failed records a step that failed and goes on as it says: on with the
// next step, into its recover steps, or, by default and when the owner
// lost what it needs, to the run's end.
func (j *job) failed(step engine.Step, record workflows.StepRun, out outcome) *ending {
	j.records = append(j.records, record)
	onFailure, _ := step.Fields["onFailure"].(string)
	switch {
	case out.lost:
		return &ending{code: out.failed, lost: true}
	case onFailure == "continue":
		j.goTo(step.Path, j.prog.Next(step.Path))
	case onFailure == "recover":
		j.goTo(step.Path, j.prog.Into(step.Path, "recover"))
	case out.failed == workflows.ErrorAgentLimit:
		// Named, as it counts toward no pause (FailedInARow).
		return &ending{code: out.failed}
	default:
		return &ending{code: workflows.ErrorStepFailed}
	}
	return nil
}

// goTo moves the position at from to the step at to: the run's own, or
// its branch's, which ends where to is "".
func (j *job) goTo(from, to string) {
	j.moved = true
	if from == j.next.Position {
		j.next.Position = to
		return
	}
	if to == "" {
		to = workflows.BranchEnded
	}
	j.next.Data[workflows.BranchKey(engine.BranchOf(from))] = to
}

// settle is the run as the move leaves it: ended after its last step,
// running while a position moved, else waiting until the first time one
// of its steps waits for (its deadline at the latest).
func (j *job) settle(now time.Time) workflows.Run {
	next := j.next
	next.UpdatedAt, next.WaitUntil = now, time.Time{}
	switch {
	case next.Position == "":
		next.State, next.EndedAt = workflows.RunSucceeded, now
	case !j.moved:
		next.State, next.WaitUntil = workflows.RunWaiting, j.waitUntil
		if next.WaitUntil.IsZero() || next.WaitUntil.After(next.Deadline) {
			next.WaitUntil = next.Deadline
		}
	}
	return next
}

// finish ends the run as a step of the job ended it, with what the job's
// steps did before and the steps of other branches it leaves skipped.
func (s *Service) finish(ctx context.Context, j *job, e ending) error {
	if err := s.closeBranches(ctx, j); err != nil {
		return err
	}
	switch {
	case e.lost:
		return s.lostAt(ctx, j.w, j.r, j.next, j.records, e.code, j.acted...)
	case e.canceled:
		return s.cancelAt(ctx, j)
	}
	return s.endAt(ctx, j.w, j.r, j.next, j.records, e.code, j.acted...)
}

// cancelAt ends the run as canceled, by no person.
func (s *Service) cancelAt(ctx context.Context, j *job) error {
	now := s.p.Now()
	next := j.next
	next.State, next.WaitUntil, next.UpdatedAt, next.EndedAt = workflows.RunCanceled, time.Time{}, now, now
	ev := workflows.RunEventOf(next)
	ev.Acted = j.acted
	err := s.move(ctx, next, j.r, j.records, ev)
	if err != nil {
		return settled(err)
	}
	s.recordBy(ctx, audit.WorkflowRunCanceled, next)
	return nil
}

func deref(o *outcome) outcome {
	if o == nil {
		return outcome{}
	}
	return *o
}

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
