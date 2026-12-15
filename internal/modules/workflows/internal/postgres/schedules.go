// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

// What the round claims: waits that ended, schedules that are due.

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
)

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

// FailedInARow implements workflows.RunStore.
func (s *Store) FailedInARow(ctx context.Context, workflowID uuid.UUID, n int) (int, error) {
	states, err := s.q(ctx).LastEnded(ctx, gen.LastEndedParams{WorkflowID: workflowID, Limit: safecast.IntToInt32(n)})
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

// DueSchedule implements workflows.RunStore.
func (s *Store) DueSchedule(ctx context.Context, now time.Time, l workflows.RunLimits, fire workflows.Fire) (bool, workflows.Run, error) {
	claimed := false
	var started workflows.Run
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		row, err := q.DueSchedule(ctx, now)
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
		})
		var due time.Time
		if row.DueAt != nil {
			due = *row.DueAt
		}
		// A time of an older version, or one that passed while the
		// workflow was disabled (it changed after it), fires nothing.
		current := row.DueAt != nil && row.DueVersion.Valid && int(row.DueVersion.Int32) == w.Version && !due.Before(w.UpdatedAt)
		next, start, err := fire(w, due, current)
		if err != nil {
			return err
		}
		if err := q.SetSchedule(ctx, gen.SetScheduleParams{WorkflowID: w.ID, Version: row.Version, DueAt: next}); err != nil {
			return err
		}
		if start == nil {
			return nil
		}
		r, added, err := s.insertRun(ctx, q, *start, l)
		if added {
			started = r
		}
		return err
	})
	return claimed, started, err
}
