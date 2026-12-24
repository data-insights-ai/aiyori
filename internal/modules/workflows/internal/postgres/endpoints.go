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
// the version's waiting runs, each with its job, commit together, under
// the locks a write of a version takes, in its order.
func (s *Store) Confirm(ctx context.Context, c workflows.Confirmation) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		if err := s.confirmable(ctx, q, c); err != nil {
			return err
		}
		version := version32(c.Version)
		err := q.InsertConfirmation(ctx, gen.InsertConfirmationParams{WorkflowID: c.WorkflowID, Version: version, ConfirmedBy: c.By, ConfirmedAt: c.At})
		if err != nil {
			return err
		}
		woken, err := q.WakeVersion(ctx, gen.WakeVersionParams{Now: c.At, WorkflowID: c.WorkflowID, Version: version})
		if err != nil {
			return err
		}
		if err := s.enqueue(ctx, woken); err != nil {
			return err
		}
		return s.dropUnconfirmed(ctx, q, c.WorkflowID, c.Version)
	})
}

// confirmable locks c's workflow and checks that c still holds for it.
func (s *Store) confirmable(ctx context.Context, q *gen.Queries, c workflows.Confirmation) error {
	if err := q.LockWorkflowRuns(ctx, c.WorkflowID); err != nil {
		return err
	}
	at, err := q.WorkflowForUpdate(ctx, c.WorkflowID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return workflows.ErrNotFound
	case err != nil:
		return err
	case int(at.Version) != c.Version:
		return workflows.ErrStale
	case !c.Asked:
		return nil
	}
	asked, err := q.AskedOnlyFor(ctx, gen.AskedOnlyForParams{WorkflowID: c.WorkflowID, Version: at.Version, PersonID: c.By})
	if err == nil && !asked {
		return workflows.ErrUnseen
	}
	return err
}

// enqueue gives each run a job, in ctx's transaction.
func (s *Store) enqueue(ctx context.Context, runs []uuid.UUID) error {
	tx, _ := pgxbackend.TxFromContext(ctx)
	for _, id := range runs {
		if err := s.queue.EnqueueTx(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// supersede ends, with the save of w's new version, what its other
// versions' calls waited for: it tells each person and wakes the runs,
// which end at a call nobody can confirm any more.
func (s *Store) supersede(ctx context.Context, q *gen.Queries, w workflows.Workflow) error {
	rows, err := q.Superseded(ctx, gen.SupersededParams{WorkflowID: w.ID, Version: version32(w.Version)})
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := s.tellChanged(ctx, r.ID, []uuid.UUID{r.PersonID}); err != nil {
			return err
		}
	}
	woken, err := q.WakeSuperseded(ctx, gen.WakeSupersededParams{Now: w.UpdatedAt, WorkflowID: w.ID, Version: version32(w.Version)})
	if err != nil {
		return err
	}
	return s.enqueue(ctx, woken)
}

// ConfirmedBy implements workflows.Store.
func (s *Store) ConfirmedBy(ctx context.Context, workflowID uuid.UUID, version int) ([]uuid.UUID, error) {
	return s.q(ctx).ConfirmedBy(ctx, gen.ConfirmedByParams{WorkflowID: workflowID, Version: version32(version)})
}

// StepOf implements workflows.Store.
func (s *Store) StepOf(ctx context.Context, effectID uuid.UUID) (workflows.PostedStep, error) {
	r, err := s.q(ctx).StepOfEffect(ctx, effectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflows.PostedStep{}, workflows.ErrNotFound
	}
	if err != nil {
		return workflows.PostedStep{}, err
	}
	return workflows.PostedStep{
		RunID: r.RunID, WorkflowID: r.WorkflowID, Version: int(r.Version), ChannelID: r.ChannelID, Depth: int(r.Depth), Path: r.Path, Kind: r.Kind,
	}, nil
}

// RunHeads implements workflows.RunStore.
func (s *Store) RunHeads(ctx context.Context, ids []uuid.UUID) ([]workflows.Run, error) {
	rows, err := s.q(ctx).RunHeads(ctx, ids)
	out := make([]workflows.Run, len(rows))
	for i, r := range rows {
		out[i] = workflows.Run{ID: r.ID, WorkflowID: r.WorkflowID, Version: int(r.Version), ChannelID: r.ChannelID, CreatedAt: r.CreatedAt}
	}
	return out, err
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
// the update's transaction, and ends what older ones waited for.
func (s *Store) saveVersion(ctx context.Context, q *gen.Queries, w workflows.Workflow, newVersion bool, by uuid.UUID, enables bool) error {
	if newVersion {
		err := q.InsertVersion(ctx, gen.InsertVersionParams{
			WorkflowID: w.ID, Version: version32(w.Version), Definition: w.Definition,
			CreatedBy: nullable(by), CreatedAt: w.UpdatedAt,
		})
		if err != nil {
			return err
		}
		if err := s.supersede(ctx, q, w); err != nil {
			return err
		}
	}
	if !enables {
		return nil
	}
	return setEnabler(ctx, q, w, by, w.UpdatedAt)
}
