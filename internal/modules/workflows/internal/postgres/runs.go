// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// VersionOf implements workflows.RunStore.
func (s *Store) VersionOf(ctx context.Context, workflowID uuid.UUID, version int) ([]byte, error) {
	def, err := s.q(ctx).VersionOf(ctx, gen.VersionOfParams{WorkflowID: workflowID, Version: safecast.IntToInt32(version)})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, workflows.ErrNotFound
	}
	return def, err
}

// Triggered implements workflows.RunStore.
func (s *Store) Triggered(ctx context.Context, kind string, channelID uuid.UUID) ([]workflows.Workflow, error) {
	rows, err := s.q(ctx).Triggered(ctx, gen.TriggeredParams{Kind: kind, ChannelID: channelID})
	out := make([]workflows.Workflow, len(rows))
	for i, r := range rows {
		out[i] = toWorkflow(gen.WorkflowRow(r))
	}
	return out, err
}

// TriggeredEverywhere implements workflows.RunStore.
func (s *Store) TriggeredEverywhere(ctx context.Context, kind string, after uuid.UUID, limit int) ([]workflows.Armed, error) {
	rows, err := s.q(ctx).TriggeredEverywhere(ctx, gen.TriggeredEverywhereParams{Kind: kind, After: after, Lim: safecast.IntToInt32(limit)})
	out := make([]workflows.Armed, len(rows))
	for i, r := range rows {
		w := toWorkflow(gen.WorkflowRow{
			ID: r.ID, Scope: r.Scope, ChannelID: r.ChannelID, OwnerID: r.OwnerID, Name: r.Name, Enabled: r.Enabled, Version: r.Version,
			CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Definition: r.Definition, AccountID: r.AccountID, Autonomy: r.Autonomy,
			PausedReason: r.PausedReason, LabelID: r.LabelID, PersonID: r.PersonID, CopyLimits: r.CopyLimits,
			Builtin: r.Builtin,
		})
		out[i] = workflows.Armed{Workflow: w, Since: r.Since}
	}
	return out, err
}

// InsertRun implements workflows.RunStore: it counts and adds under the
// workflow's lock, so two triggers at once cannot pass its limits.
func (s *Store) InsertRun(ctx context.Context, r workflows.Run, l workflows.RunLimits) (workflows.Run, bool, error) {
	var out workflows.Run
	var added bool
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		var err error
		out, added, err = s.insertRun(ctx, s.q(ctx), r, l)
		return err
	})
	return out, added, err
}

func (s *Store) insertRun(ctx context.Context, q *gen.Queries, r workflows.Run, l workflows.RunLimits) (workflows.Run, bool, error) {
	if err := q.LockWorkflowRuns(ctx, r.WorkflowID); err != nil {
		return workflows.Run{}, false, err
	}
	had, err := q.RunByTrigger(ctx, gen.RunByTriggerParams{WorkflowID: r.WorkflowID, TriggerKey: r.TriggerKey})
	switch {
	case err == nil:
		run, err := toRun(had)
		return run, false, err
	case !errors.Is(err, pgx.ErrNoRows):
		return workflows.Run{}, false, err
	}
	hour, err := q.CountRunsSince(ctx, gen.CountRunsSinceParams{
		WorkflowID: r.WorkflowID, ChannelID: runChannel(r), Since: r.CreatedAt.Add(-time.Hour),
	})
	if err != nil {
		return workflows.Run{}, false, err
	}
	open, err := q.CountOpenRuns(ctx, gen.CountOpenRunsParams{WorkflowID: r.WorkflowID, ChannelID: runChannel(r)})
	if err != nil {
		return workflows.Run{}, false, err
	}
	r = workflows.Limited(r, int(hour), int(open), l)
	data, err := encodeData(r.Data)
	if err != nil {
		return workflows.Run{}, false, err
	}
	err = q.InsertRun(ctx, gen.InsertRunParams{
		ID: r.ID, WorkflowID: r.WorkflowID, Version: safecast.IntToInt32(r.Version), ChannelID: runChannel(r), State: string(r.State),
		Trigger: r.Trigger, TriggerKey: r.TriggerKey, StartedBy: nullable(r.StartedBy), Depth: safecast.IntToInt32(r.Depth), Data: data,
		Position: r.Position, WaitUntil: timePtr(r.WaitUntil), Deadline: r.Deadline, Error: textPtr(r.Error),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, EndedAt: timePtr(r.EndedAt), PersonID: nullable(r.PersonID),
	})
	if err != nil {
		return workflows.Run{}, false, err
	}
	if err := s.after(ctx, r); err != nil {
		return workflows.Run{}, false, err
	}
	return r, true, nil
}

// RunByTrigger implements workflows.RunStore.
func (s *Store) RunByTrigger(ctx context.Context, workflowID uuid.UUID, triggerKey string) (workflows.Run, error) {
	return oneRun(s.q(ctx).RunByTrigger(ctx, gen.RunByTriggerParams{WorkflowID: workflowID, TriggerKey: triggerKey}))
}

// after enqueues a running run's job and tells the run's channel.
func (s *Store) after(ctx context.Context, r workflows.Run) error {
	if r.State == workflows.RunRunning && !r.Held {
		tx, _ := pgxbackend.TxFromContext(ctx)
		if err := s.queue.EnqueueTx(ctx, tx, r.ID); err != nil {
			return err
		}
	}
	return s.writeRunEvent(ctx, workflows.RunEventOf(r))
}

func (s *Store) writeRunEvent(ctx context.Context, ev workflows.RunEvent) error {
	payload, err := ev.Payload()
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	if err := s.events.Write(ctx, outbox.Live(ev.Topic(), workflows.EventRunChanged, payload)); err != nil {
		return fmt.Errorf("write event: %w", err)
	}
	// Recorded in the transaction, the entry commits with the move.
	for _, e := range ev.Acted {
		s.audit.Record(ctx, e)
	}
	if err := s.keepUnconfirmed(ctx, s.q(ctx), ev.Unconfirmed); err != nil {
		return err
	}
	return s.notify(ctx, ev.Notices)
}

// notify writes the notices a change makes in its transaction.
func (s *Store) notify(ctx context.Context, notices []notify.Request) error {
	for _, n := range notices {
		if err := s.events.Notify(ctx, n); err != nil {
			return fmt.Errorf("write notice: %w", err)
		}
	}
	return nil
}

// Run implements workflows.RunStore.
func (s *Store) Run(ctx context.Context, id uuid.UUID) (workflows.Run, error) {
	return oneRun(s.q(ctx).Run(ctx, id))
}

func oneRun(r gen.WorkflowsRun, err error) (workflows.Run, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return workflows.Run{}, workflows.ErrNotFound
	}
	if err != nil {
		return workflows.Run{}, err
	}
	return toRun(r)
}

// Runs implements workflows.RunStore.
func (s *Store) Runs(ctx context.Context, workflowID, channelID, before uuid.UUID, limit int) ([]workflows.Run, error) {
	rows, err := s.q(ctx).Runs(ctx, gen.RunsParams{
		WorkflowID: workflowID, ChannelID: channelID, Before: before, Limit: safecast.IntToInt32(max(limit, 1)),
	})
	if err != nil {
		return nil, err
	}
	return toRuns(rows)
}

// RunsOf implements workflows.RunStore.
func (s *Store) RunsOf(ctx context.Context, userID uuid.UUID) ([]workflows.Run, error) {
	rows, err := s.q(ctx).RunsOf(ctx, userID)
	if err != nil {
		return nil, err
	}
	return toRuns(rows)
}

// RunSteps implements workflows.RunStore.
func (s *Store) RunSteps(ctx context.Context, runID uuid.UUID) ([]workflows.StepRun, error) {
	rows, err := s.q(ctx).RunSteps(ctx, runID)
	out := make([]workflows.StepRun, len(rows))
	for i, r := range rows {
		out[i] = toStep(r)
	}
	return out, err
}

// ClaimStep implements workflows.RunStore: under the run's row lock, so
// a move that is changing the run's position makes it wait and then find
// the run moved on.
func (s *Store) ClaimStep(ctx context.Context, runID uuid.UUID, step workflows.StepRun) (workflows.StepRun, error) {
	out := step
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		r, err := q.RunForUpdate(ctx, runID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return workflows.ErrNotFound
		case err != nil:
			return err
		case r.State != string(workflows.RunRunning):
			return fmt.Errorf("%w: the run moved on", workflows.ErrConflict)
		}
		run, err := toRun(r)
		if err != nil {
			return err
		}
		if !run.At(step.Path) {
			return fmt.Errorf("%w: the run moved on", workflows.ErrConflict)
		}
		had, err := q.RunStep(ctx, gen.RunStepParams{RunID: runID, Path: step.Path})
		switch {
		case err == nil && had.State == string(workflows.StepRunning):
			out = toStep(had)
			return nil
		case err == nil:
			// A step a retry runs again: a new attempt, with a new effect id
			// unless the step acted before it failed.
			if toStep(had).Acted() {
				out.EffectID = had.EffectID
			}
			return q.UpdateRunStep(ctx, stepUpdate(runID, out))
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		return q.InsertRunStep(ctx, gen.InsertRunStepParams{
			RunID: runID, Path: step.Path, StepID: step.StepID, Kind: step.Kind, State: string(step.State),
			EffectID: step.EffectID, Error: textPtr(step.Error), StartedAt: step.StartedAt, EndedAt: timePtr(step.EndedAt),
		})
	})
	return out, err
}

// lockedRun takes the workflow's lock, then the run's, and returns the
// run if it is still as from left it: its state, position and last
// change. An erasure moves the last change, so a job that read the run
// before it writes nothing back over it.
func lockedRun(ctx context.Context, q *gen.Queries, from workflows.Run) (gen.WorkflowsRun, error) {
	if err := q.LockWorkflowRuns(ctx, from.WorkflowID); err != nil {
		return gen.WorkflowsRun{}, err
	}
	r, err := q.RunForUpdate(ctx, from.ID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return gen.WorkflowsRun{}, workflows.ErrNotFound
	case err != nil:
		return gen.WorkflowsRun{}, err
	case r.State != string(from.State) || r.Position != from.Position || !r.UpdatedAt.Equal(from.UpdatedAt.Round(time.Microsecond)):
		return gen.WorkflowsRun{}, fmt.Errorf("%w: the run moved on", workflows.ErrConflict)
	}
	return r, nil
}

// MoveRun implements workflows.RunStore.
func (s *Store) MoveRun(ctx context.Context, next, from workflows.Run, steps []workflows.StepRun, ev workflows.RunEvent) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		r, err := lockedRun(ctx, q, from)
		if err != nil {
			return err
		}
		if err := s.updateRun(ctx, q, next); err != nil {
			return err
		}
		for _, st := range steps {
			if err := s.upsertStep(ctx, q, next.ID, st); err != nil {
				return err
			}
		}
		if next.State == workflows.RunRunning && !next.Held {
			tx, _ := pgxbackend.TxFromContext(ctx)
			if err := s.queue.EnqueueTx(ctx, tx, next.ID); err != nil {
				return err
			}
		}
		if err := s.writeRunEvent(ctx, ev); err != nil {
			return err
		}
		if !next.State.Ended() || !holdsPlace(workflows.RunState(r.State)) {
			return nil
		}
		return s.startQueued(ctx, q, next.WorkflowID, runChannel(next), next.UpdatedAt)
	})
}

// holdsPlace reports whether a run in st counts among the runs at once:
// only one that ends from such a state frees a place for a queued one.
func holdsPlace(st workflows.RunState) bool {
	return st == workflows.RunRunning || st == workflows.RunWaiting
}

// RetryRun implements workflows.RunStore.
func (s *Store) RetryRun(ctx context.Context, next, from workflows.Run, l workflows.RunLimits) (workflows.Run, error) {
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		r, err := lockedRun(ctx, q, from)
		if err != nil {
			return err
		}
		if expired(r.Data) {
			return workflows.ErrDataExpired
		}
		w, err := q.WorkflowState(ctx, from.WorkflowID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return workflows.ErrNotFound
		case err != nil:
			return err
		case !stateOf(w).Acts() ||
			int(w.Version) != from.Version:
			return fmt.Errorf("%w: the workflow is disabled or at another version", workflows.ErrConflict)
		}
		open, err := q.CountOpenRuns(ctx, gen.CountOpenRunsParams{WorkflowID: from.WorkflowID, ChannelID: runChannel(from)})
		if err != nil {
			return err
		}
		next.State = workflows.RunRunning
		if int(open) >= l.AtOnce {
			next.State = workflows.RunQueued
		}
		if err := s.updateRun(ctx, q, next); err != nil {
			return err
		}
		return s.after(ctx, next)
	})
	return next, err
}

func (s *Store) updateRun(ctx context.Context, q *gen.Queries, r workflows.Run) error {
	data, err := encodeData(r.Data)
	if err != nil {
		return err
	}
	return q.UpdateRun(ctx, gen.UpdateRunParams{
		ID: r.ID, State: string(r.State), Data: data, Position: r.Position, WaitUntil: timePtr(r.WaitUntil),
		Error: textPtr(r.Error), UpdatedAt: r.UpdatedAt, EndedAt: timePtr(r.EndedAt),
	})
}

func (s *Store) upsertStep(ctx context.Context, q *gen.Queries, runID uuid.UUID, st workflows.StepRun) error {
	_, err := q.RunStep(ctx, gen.RunStepParams{RunID: runID, Path: st.Path})
	switch {
	case err == nil:
		return q.UpdateRunStep(ctx, stepUpdate(runID, st))
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	return q.InsertRunStep(ctx, gen.InsertRunStepParams{
		RunID: runID, Path: st.Path, StepID: st.StepID, Kind: st.Kind, State: string(st.State),
		EffectID: st.EffectID, Error: textPtr(st.Error), StartedAt: st.StartedAt, EndedAt: timePtr(st.EndedAt),
	})
}

// startQueued makes the workflow's oldest queued run of a channel
// running; the caller holds the workflow's lock.
func (s *Store) startQueued(ctx context.Context, q *gen.Queries, workflowID, channelID uuid.UUID, at time.Time) error {
	row, err := q.StartQueued(ctx, gen.StartQueuedParams{WorkflowID: workflowID, ChannelID: channelID, At: at})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	r, err := toRun(row)
	if err != nil {
		return err
	}
	return s.after(ctx, r)
}

// stateOf is the workflow a retry reads: a person's own row has its
// person in person_id, not in owner_id (rowOwner).
func stateOf(w gen.WorkflowStateRow) workflows.Workflow {
	out := workflows.Workflow{Scope: workflows.Scope(w.Scope), Enabled: w.Enabled, OwnerID: orZero(w.OwnerID)}
	if out.Personal() {
		out.OwnerID = orZero(w.PersonID)
	}
	return out
}
