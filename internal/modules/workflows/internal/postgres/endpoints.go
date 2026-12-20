// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
)

// Confirm implements workflows.Store: the confirmation and the wake of
// the version's waiting runs, each with its job, commit together.
func (s *Store) Confirm(ctx context.Context, workflowID uuid.UUID, version int, by uuid.UUID, at time.Time) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		err := q.InsertConfirmation(ctx, gen.InsertConfirmationParams{WorkflowID: workflowID, Version: version32(version), ConfirmedBy: by, ConfirmedAt: at})
		if err != nil {
			return err
		}
		woken, err := q.WakeVersion(ctx, gen.WakeVersionParams{Now: at, WorkflowID: workflowID, Version: version32(version)})
		if err != nil {
			return err
		}
		tx, _ := pgxbackend.TxFromContext(ctx)
		for _, id := range woken {
			if err := s.queue.EnqueueTx(ctx, tx, id); err != nil {
				return err
			}
		}
		return s.dropUnconfirmed(ctx, q, workflowID, version)
	})
}

// ConfirmedBy implements workflows.Store.
func (s *Store) ConfirmedBy(ctx context.Context, workflowID uuid.UUID, version int) ([]uuid.UUID, error) {
	return s.q(ctx).ConfirmedBy(ctx, gen.ConfirmedByParams{WorkflowID: workflowID, Version: version32(version)})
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

// setEnabler records, in the save's transaction, who wrote or enabled
// w's version: a version is never saved without the one whose yes
// counts for its calls.
func setEnabler(ctx context.Context, q *gen.Queries, w workflows.Workflow, by uuid.UUID, at time.Time) error {
	if by == (uuid.UUID{}) {
		return nil
	}
	return q.SetEnabler(ctx, gen.SetEnablerParams{
		WorkflowID: w.ID, Version: version32(w.Version), EnabledBy: by, EnabledAt: at,
	})
}

// EnablerOf implements workflows.Store.
func (s *Store) EnablerOf(ctx context.Context, workflowID uuid.UUID, version int) (uuid.UUID, error) {
	by, err := s.q(ctx).EnablerOf(ctx, gen.EnablerOfParams{WorkflowID: workflowID, Version: version32(version)})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.UUID{}, workflows.ErrNotFound
	}
	return by, err
}

// dropConfirmations takes what a removed workflow's versions held for
// their calls: who confirmed and enabled them, and whom they waited for.
func dropConfirmations(ctx context.Context, q *gen.Queries, id uuid.UUID) error {
	if err := q.DeleteConfirmations(ctx, id); err != nil {
		return err
	}
	if err := q.DeleteEnablers(ctx, id); err != nil {
		return err
	}
	return q.DeleteUnconfirmedOf(ctx, id)
}

// saveVersion stores a new version of w and who wrote or enabled it, in
// the update's transaction.
func saveVersion(ctx context.Context, q *gen.Queries, w workflows.Workflow, newVersion bool, by uuid.UUID, enables bool) error {
	if newVersion {
		err := q.InsertVersion(ctx, gen.InsertVersionParams{
			WorkflowID: w.ID, Version: version32(w.Version), Definition: w.Definition,
			CreatedBy: nullable(by), CreatedAt: w.UpdatedAt,
		})
		if err != nil {
			return err
		}
	}
	if !enables {
		return nil
	}
	return setEnabler(ctx, q, w, by, w.UpdatedAt)
}
