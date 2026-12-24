// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

// What the round claims: waits that ended, runs past their deadline or
// left without a job, schedules that are due.

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
)

// Queue enqueues the module's jobs in a transaction: a run's next step,
// and the retirement of a workflow's account; internal/jobs
// implements it.
type Queue interface {
	EnqueueTx(ctx context.Context, tx pgx.Tx, runID uuid.UUID) error
	RequeueTx(ctx context.Context, tx pgx.Tx, runID uuid.UUID) error
	RetireTx(ctx context.Context, tx pgx.Tx, accountID, workflowID uuid.UUID) error
}

// WakeRuns implements workflows.RunStore.
func (s *Store) WakeRuns(ctx context.Context, now time.Time, limit int) (int, error) {
	var n int
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		rows, err := s.q(ctx).WakeRuns(ctx, gen.WakeRunsParams{Now: now, MaxRuns: safecast.IntToInt32(limit)})
		if err != nil {
			return err
		}
		tx, _ := pgxbackend.TxFromContext(ctx)
		for _, r := range rows {
			if err := s.queue.EnqueueTx(ctx, tx, r.ID); err != nil {
				return err
			}
		}
		n = len(rows)
		return nil
	})
	return n, err
}

// WakeStep implements workflows.RunStore: the run's job is enqueued in the
// wake's transaction, also beside one at work on it, which may have read
// the run before the wake (jobs.advanceArgs).
func (s *Store) WakeStep(ctx context.Context, effectID uuid.UUID, now time.Time) (bool, error) {
	var woke bool
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		id, err := s.q(ctx).WakeStep(ctx, gen.WakeStepParams{Now: now, EffectID: effectID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		tx, _ := pgxbackend.TxFromContext(ctx)
		woke = true
		return s.queue.EnqueueTx(ctx, tx, id)
	})
	return woke, err
}

// RunAtStep implements workflows.RunStore.
func (s *Store) RunAtStep(ctx context.Context, effectID uuid.UUID) (workflows.Run, error) {
	r, err := s.q(ctx).RunAtStep(ctx, effectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflows.Run{}, workflows.ErrNotFound
	}
	if err != nil {
		return workflows.Run{}, err
	}
	return toRun(r)
}

// OverdueRuns implements workflows.RunStore.
func (s *Store) OverdueRuns(ctx context.Context, now time.Time, limit int) ([]workflows.Run, error) {
	rows, err := s.q(ctx).OverdueRuns(ctx, gen.OverdueRunsParams{Now: now, MaxRuns: safecast.IntToInt32(limit)})
	if err != nil {
		return nil, err
	}
	return toRuns(rows)
}

// RequeueIdle implements workflows.RunStore: a run whose job River gave up
// on, or that ended without moving it, gets a new one, and sweeps never
// have more than one of theirs per run.
func (s *Store) RequeueIdle(ctx context.Context, before time.Time, limit int) (int, error) {
	var n int
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		ids, err := s.q(ctx).IdleRunning(ctx, gen.IdleRunningParams{Before: before, MaxRuns: safecast.IntToInt32(limit)})
		if err != nil {
			return err
		}
		tx, _ := pgxbackend.TxFromContext(ctx)
		for _, id := range ids {
			if err := s.queue.RequeueTx(ctx, tx, id); err != nil {
				return err
			}
		}
		n = len(ids)
		return nil
	})
	return n, err
}

// FailedInARow implements workflows.RunStore.
func (s *Store) FailedInARow(ctx context.Context, workflowID, channelID uuid.UUID, n int) (int, error) {
	states, err := s.q(ctx).LastEnded(ctx, gen.LastEndedParams{WorkflowID: workflowID, ChannelID: channelID, MaxRuns: safecast.IntToInt32(n)})
	if err != nil {
		return 0, err
	}
	count := 0
	for _, st := range states {
		if st != string(workflows.RunFailed) {
			break
		}
		count++
	}
	return count, nil
}

// dueCandidates is how many due schedules one claim looks at; another
// replica's round may hold some of them.
const dueCandidates = 10

// DueSchedule implements workflows.RunStore. It takes a candidate's
// workflow lock before its row, in the order InsertRun and the owner's
// change take them, and reads it again under both: another round that
// fired it meanwhile has moved its next time, so it is no longer due.
func (s *Store) DueSchedule(ctx context.Context, now time.Time, skip []uuid.UUID, fire workflows.Fire) (uuid.UUID, []workflows.Run, error) {
	ids, err := s.q(ctx).DueSchedules(ctx, gen.DueSchedulesParams{Now: now, MaxWorkflows: dueCandidates, Skip: nonNil(skip)})
	if err != nil {
		return uuid.UUID{}, nil, err
	}
	for _, id := range ids {
		claimed, started, err := s.dueSchedule(ctx, id, now, fire)
		if err != nil || claimed {
			return id, started, err
		}
	}
	return uuid.UUID{}, nil, nil
}

func (s *Store) dueSchedule(ctx context.Context, id uuid.UUID, now time.Time, fire workflows.Fire) (bool, []workflows.Run, error) {
	claimed := false
	var started []workflows.Run
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		if err := q.LockWorkflowRuns(ctx, id); err != nil {
			return err
		}
		row, err := q.DueSchedule(ctx, gen.DueScheduleParams{ID: id, Now: now})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		claimed = true
		w := toWorkflow(gen.WorkflowRow{
			ID: row.ID, Scope: row.Scope, ChannelID: row.ChannelID, OwnerID: row.OwnerID, Name: row.Name, Enabled: row.Enabled,
			Version: row.Version, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, Definition: row.Definition, AccountID: row.AccountID,
			Autonomy: row.Autonomy, PausedReason: row.PausedReason, LabelID: row.LabelID, PersonID: row.PersonID, CopyLimits: row.CopyLimits,
			Builtin: row.Builtin,
		})
		var due time.Time
		if row.DueAt != nil {
			due = *row.DueAt
		}
		// A time of an older version, or one that passed while the
		// workflow was disabled (it changed after it), fires nothing.
		current := row.DueAt != nil && row.DueVersion.Valid && int(row.DueVersion.Int32) == w.Version && !due.Before(w.UpdatedAt)
		next, starts, err := fire(w, due, current)
		if err != nil {
			return err
		}
		if err := q.SetSchedule(ctx, gen.SetScheduleParams{WorkflowID: w.ID, Version: row.Version, DueAt: next}); err != nil {
			return err
		}
		started, err = s.insertStarts(ctx, q, starts)
		return err
	})
	return claimed, started, err
}

// insertStarts inserts the runs a schedule started, one per labeled
// channel for a workspace workflow, each its own job on the queue, and
// returns those it added.
func (s *Store) insertStarts(ctx context.Context, q *gen.Queries, starts []workflows.Start) ([]workflows.Run, error) {
	var started []workflows.Run
	for _, st := range starts {
		r, added, err := s.insertRun(ctx, q, st.Run, st.Limits)
		if err != nil {
			return nil, err
		}
		if added {
			started = append(started, r)
		}
	}
	return started, nil
}

// OpenRuns implements workflows.RunStore.
func (s *Store) OpenRuns(ctx context.Context) (map[workflows.RunState]int, time.Time, error) {
	q := s.q(ctx)
	rows, err := q.OpenRunCounts(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	open := make(map[workflows.RunState]int, len(rows))
	for _, r := range rows {
		open[workflows.RunState(r.State)] = int(r.Runs)
	}
	oldest, err := q.OldestRunning(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	return open, oldest, nil
}

// ExpireRunData implements workflows.RunStore.
func (s *Store) ExpireRunData(ctx context.Context, e records.Expiry, held workflows.Holds, limit int) (int, error) {
	var n int64
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		h, err := holdsIn(ctx, q, held)
		if err != nil {
			return err
		}
		n, err = q.ExpireRunData(ctx, gen.ExpireRunDataParams{
			Before: e.Before, ChannelID: e.Channel, HeldChannels: h.Channels, Custodians: h.Custodians,
			MaxRuns: safecast.IntToInt32(limit),
		})
		return err
	})
	return int(n), err
}

func nonNil(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

// AbandonedSteps implements workflows.RunStore.
func (s *Store) AbandonedSteps(ctx context.Context, kind string, workflowID uuid.UUID, limit int) ([]workflows.Abandoned, error) {
	rows, err := s.q(ctx).AbandonedSteps(ctx, gen.AbandonedStepsParams{Kind: kind, WorkflowID: workflowID, MaxSteps: safecast.IntToInt32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]workflows.Abandoned, 0, len(rows))
	for _, r := range rows {
		owner := orZero(r.OwnerID)
		if r.PersonID != nil {
			owner = *r.PersonID
		}
		out = append(out, workflows.Abandoned{
			RunID: r.RunID, WorkflowID: r.WorkflowID, RunState: workflows.RunState(r.RunState), RunError: orEmpty(r.RunError),
			Workflow: workflows.Workflow{
				ID: r.WorkflowID, Scope: workflows.Scope(r.Scope), OwnerID: owner, AccountID: orZero(r.AccountID),
			},
			Step: workflows.StepRun{
				Path: r.Path, StepID: r.StepID, Kind: r.Kind, State: workflows.StepRunning, EffectID: r.EffectID, StartedAt: r.StartedAt,
			},
		})
	}
	return out, nil
}

// SettleAbandoned implements workflows.RunStore.
func (s *Store) SettleAbandoned(ctx context.Context, ab workflows.Abandoned, end workflows.StepRun, cancel func(ctx context.Context) error) (bool, error) {
	settled := false
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		if err := q.LockWorkflowRuns(ctx, ab.WorkflowID); err != nil {
			return err
		}
		r, err := q.RunForUpdate(ctx, ab.RunID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil || !workflows.RunState(r.State).Ended() {
			return err
		}
		// The step ends first, only while it still runs with ab's effect; a
		// failing cancel rolls that back.
		n, err := q.EndStep(ctx, gen.EndStepParams{
			State: string(end.State), Error: textPtr(end.Error), EndedAt: timePtr(end.EndedAt), RunID: ab.RunID, Path: ab.Step.Path,
			EffectID: ab.Step.EffectID,
		})
		if settled = n == 1; err != nil || !settled {
			return err
		}
		return cancel(ctx)
	})
	return settled && err == nil, err
}

// BusiestWorkflows implements workflows.RunStore.
func (s *Store) BusiestWorkflows(ctx context.Context, since time.Time, n int) ([]workflows.RunUse, error) {
	rows, err := s.q(ctx).BusiestWorkflows(ctx, gen.BusiestWorkflowsParams{Since: since, Max: safecast.IntToInt32(n)})
	out := make([]workflows.RunUse, len(rows))
	for i, r := range rows {
		out[i] = workflows.RunUse{WorkflowID: r.WorkflowID, Name: r.Name, ChannelID: r.ChannelID, LastHour: int(r.LastHour), Open: int(r.Open)}
	}
	return out, err
}
