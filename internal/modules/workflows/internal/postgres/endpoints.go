// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
)

// Confirm implements workflows.Store: the confirmation and the wake of
// the version's waiting runs, each with its job, commit together.
func (s *Store) Confirm(ctx context.Context, workflowID uuid.UUID, version int, by uuid.UUID, at time.Time) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		v := safecast.IntToInt32(min(version, 1<<30))
		err := q.InsertConfirmation(ctx, gen.InsertConfirmationParams{WorkflowID: workflowID, Version: v, ConfirmedBy: by, ConfirmedAt: at})
		if err != nil {
			return err
		}
		woken, err := q.WakeVersion(ctx, gen.WakeVersionParams{Now: at, WorkflowID: workflowID, Version: v})
		if err != nil {
			return err
		}
		tx, _ := pgxbackend.TxFromContext(ctx)
		for _, id := range woken {
			if err := s.queue.EnqueueTx(ctx, tx, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// ConfirmedBy implements workflows.Store.
func (s *Store) ConfirmedBy(ctx context.Context, workflowID uuid.UUID, version int) ([]uuid.UUID, error) {
	return s.q(ctx).ConfirmedBy(ctx, gen.ConfirmedByParams{WorkflowID: workflowID, Version: safecast.IntToInt32(min(version, 1<<30))})
}

// PostOf implements workflows.Store.
func (s *Store) PostOf(ctx context.Context, messageID uuid.UUID) (workflows.PostedStep, error) {
	r, err := s.q(ctx).PostOfMessage(ctx, messageID)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflows.PostedStep{}, workflows.ErrNotFound
	}
	if err != nil {
		return workflows.PostedStep{}, err
	}
	return workflows.PostedStep{RunID: r.RunID, WorkflowID: r.WorkflowID, Version: int(r.Version), ChannelID: r.ChannelID, Path: r.Path}, nil
}
