// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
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
	hour, err := q.CountRunsSince(ctx, gen.CountRunsSinceParams{WorkflowID: r.WorkflowID, Since: r.CreatedAt.Add(-time.Hour)})
	if err != nil {
		return workflows.Run{}, false, err
	}
	open, err := q.CountOpenRuns(ctx, r.WorkflowID)
	if err != nil {
		return workflows.Run{}, false, err
	}
	r = workflows.Limited(r, int(hour), int(open), l)
	data, err := encodeData(r.Data)
	if err != nil {
		return workflows.Run{}, false, err
	}
	err = q.InsertRun(ctx, gen.InsertRunParams{
		ID: r.ID, WorkflowID: r.WorkflowID, Version: safecast.IntToInt32(r.Version), ChannelID: r.ChannelID, State: string(r.State),
		Trigger: r.Trigger, TriggerKey: r.TriggerKey, StartedBy: nullable(r.StartedBy), Depth: safecast.IntToInt32(r.Depth), Data: data,
		Position: r.Position, WaitUntil: timePtr(r.WaitUntil), Deadline: r.Deadline, Error: textPtr(r.Error),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, EndedAt: timePtr(r.EndedAt),
	})
	if err != nil {
		return workflows.Run{}, false, err
	}
	if err := s.after(ctx, r); err != nil {
		return workflows.Run{}, false, err
	}
	return r, true, nil
}

// after enqueues a running run's job and tells the run's channel.
func (s *Store) after(ctx context.Context, r workflows.Run) error {
	if r.State == workflows.RunRunning {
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
	return nil
}

// Run implements workflows.RunStore.
func (s *Store) Run(ctx context.Context, id uuid.UUID) (workflows.Run, error) {
	r, err := s.q(ctx).Run(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflows.Run{}, workflows.ErrNotFound
	}
	if err != nil {
		return workflows.Run{}, err
	}
	return toRun(r)
}

// Runs implements workflows.RunStore.
func (s *Store) Runs(ctx context.Context, workflowID, before uuid.UUID, limit int) ([]workflows.Run, error) {
	rows, err := s.q(ctx).Runs(ctx, gen.RunsParams{WorkflowID: workflowID, Before: before, Limit: safecast.IntToInt32(max(limit, 1))})
	if err != nil {
		return nil, err
	}
	return toRuns(rows)
}

// RunsStartedBy implements workflows.RunStore.
func (s *Store) RunsStartedBy(ctx context.Context, userID uuid.UUID) ([]workflows.Run, error) {
	rows, err := s.q(ctx).RunsStartedBy(ctx, &userID)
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

// ClaimStep implements workflows.RunStore.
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
		case r.State != string(workflows.RunRunning) || r.Position != step.Path:
			return fmt.Errorf("%w: the run moved on", workflows.ErrConflict)
		}
		had, err := q.RunStep(ctx, gen.RunStepParams{RunID: runID, Path: step.Path})
		switch {
		case err == nil && had.State == string(workflows.StepRunning):
			out = toStep(had)
			return nil
		case err == nil:
			// A step a retry runs again: a new attempt with a new effect id.
			return q.UpdateRunStep(ctx, stepUpdate(runID, step))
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

// MoveRun implements workflows.RunStore: under the run's lock, so a
// cancel and a job, or two jobs, do not overwrite each other. A run that
// ends gives its place among the runs at once to the oldest queued one.
func (s *Store) MoveRun(ctx context.Context, next, from workflows.Run, steps []workflows.StepRun, ev workflows.RunEvent) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		r, err := q.RunForUpdate(ctx, next.ID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return workflows.ErrNotFound
		case err != nil:
			return err
		case r.State != string(from.State) || r.Position != from.Position:
			return fmt.Errorf("%w: the run moved on", workflows.ErrConflict)
		}
		if err := s.updateRun(ctx, q, next); err != nil {
			return err
		}
		for _, st := range steps {
			if err := s.upsertStep(ctx, q, next.ID, st); err != nil {
				return err
			}
		}
		if next.State == workflows.RunRunning {
			tx, _ := pgxbackend.TxFromContext(ctx)
			if err := s.queue.EnqueueTx(ctx, tx, next.ID); err != nil {
				return err
			}
		}
		if err := s.writeRunEvent(ctx, ev); err != nil {
			return err
		}
		if !next.State.Ended() || workflows.RunState(r.State).Ended() {
			return nil
		}
		return s.startQueued(ctx, q, next.WorkflowID, next.UpdatedAt)
	})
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

// startQueued makes the workflow's oldest queued run running.
func (s *Store) startQueued(ctx context.Context, q *gen.Queries, workflowID uuid.UUID, at time.Time) error {
	row, err := q.OldestQueued(ctx, workflowID)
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
	r.State, r.UpdatedAt = workflows.RunRunning, at
	if err := s.updateRun(ctx, q, r); err != nil {
		return err
	}
	return s.after(ctx, r)
}

// SetAccount implements workflows.RunStore.
func (s *Store) SetAccount(ctx context.Context, workflowID, accountID uuid.UUID) (uuid.UUID, error) {
	got, err := s.q(ctx).SetAccount(ctx, gen.SetAccountParams{ID: workflowID, AccountID: &accountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.UUID{}, workflows.ErrNotFound
	}
	return orZero(got), err
}

func toRuns(rows []gen.WorkflowsRun) ([]workflows.Run, error) {
	out := make([]workflows.Run, len(rows))
	for i, r := range rows {
		run, err := toRun(r)
		if err != nil {
			return nil, err
		}
		out[i] = run
	}
	return out, nil
}

func toRun(r gen.WorkflowsRun) (workflows.Run, error) {
	var data map[string]string
	if err := json.Unmarshal(r.Data, &data); err != nil {
		return workflows.Run{}, fmt.Errorf("a run's data: %w", err)
	}
	return workflows.Run{
		ID: r.ID, WorkflowID: r.WorkflowID, Version: int(r.Version), ChannelID: r.ChannelID, State: workflows.RunState(r.State),
		Trigger: r.Trigger, TriggerKey: r.TriggerKey, StartedBy: orZero(r.StartedBy), Depth: int(r.Depth), Data: data,
		Position: r.Position, WaitUntil: orZeroTime(r.WaitUntil), Deadline: r.Deadline, Error: orEmpty(r.Error),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, EndedAt: orZeroTime(r.EndedAt),
	}, nil
}

func toStep(r gen.WorkflowsRunStep) workflows.StepRun {
	return workflows.StepRun{
		Path: r.Path, StepID: r.StepID, Kind: r.Kind, State: workflows.StepState(r.State), EffectID: r.EffectID,
		Error: orEmpty(r.Error), StartedAt: r.StartedAt, EndedAt: orZeroTime(r.EndedAt),
	}
}

func stepUpdate(runID uuid.UUID, st workflows.StepRun) gen.UpdateRunStepParams {
	return gen.UpdateRunStepParams{
		RunID: runID, Path: st.Path, State: string(st.State), EffectID: st.EffectID, Error: textPtr(st.Error),
		StartedAt: st.StartedAt, EndedAt: timePtr(st.EndedAt),
	}
}

func encodeData(data map[string]string) ([]byte, error) {
	if data == nil {
		data = map[string]string{}
	}
	return json.Marshal(data, json.Deterministic(true))
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func orZeroTime(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func textPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func orEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
