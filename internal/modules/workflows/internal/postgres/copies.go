// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"cmp"
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
)

// InCopy implements workflows.Store: the copy lock of id, then fn, in one
// transaction; within one already, in it.
func (s *Store) InCopy(ctx context.Context, id uuid.UUID, fn func(ctx context.Context) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		if err := s.q(ctx).LockCopy(ctx, id); err != nil {
			return err
		}
		return fn(ctx)
	})
}

// InsertCopy implements workflows.Store: the workflow, its first version,
// who enabled and confirmed it and its account's place, in one
// transaction, so a copy that stops halfway leaves none of it.
func (s *Store) InsertCopy(ctx context.Context, c workflows.Copy) (bool, error) {
	w := c.Workflow
	added := false
	err := s.inTx(ctx, func(q *gen.Queries) error {
		ownerID, personID := rowOwner(w)
		n, err := q.InsertCopiedWorkflow(ctx, gen.InsertCopiedWorkflowParams{
			ID: w.ID, Scope: string(w.Scope), ChannelID: rowChannel(w), OwnerID: ownerID, PersonID: personID, Name: w.Name,
			Enabled: w.Enabled, CreatedAt: w.CreatedAt, AccountID: nullable(w.AccountID), PausedReason: maybe.Of(w.PausedReason),
		})
		if err != nil || n == 0 {
			return nameTaken(err)
		}
		added = true
		err = q.InsertVersion(ctx, gen.InsertVersionParams{
			WorkflowID: w.ID, Version: 1, Definition: w.Definition, CreatedBy: nullable(w.OwnerID), CreatedAt: w.CreatedAt,
		})
		if err != nil {
			return err
		}
		if err := confirmCopy(ctx, q, c, w.CreatedAt); err != nil {
			return err
		}
		if c.Place == (uuid.UUID{}) || w.AccountID == (uuid.UUID{}) {
			return nil
		}
		return q.InsertAccountPlace(ctx, gen.InsertAccountPlaceParams{AccountID: w.AccountID, ChannelID: c.Place})
	}, copyEvent(c))
	return added, err
}

// copyEvent is what a copy tells: a person's own workflow paused for
// review reaches their list of workflows, their Waiting for you list and,
// with its notice, them.
func copyEvent(c workflows.Copy) workflows.Event {
	w := c.Workflow
	if !w.Personal() {
		return workflows.Event{WorkflowID: w.ID, ChannelID: w.ChannelID, Notices: c.Notices, Commands: w.Command() != ""}
	}
	return workflows.Event{
		WorkflowID: w.ID, PersonID: w.OwnerID, Notices: c.Notices, Review: w.PausedReason == workflows.ErrorReview,
	}
}

// confirmCopy records who enabled version 1 of c's workflow and, for one
// confirmed, who confirmed its calls: its owner, or the upgrade for a
// workspace workflow (workflows.ByUpgrade).
func confirmCopy(ctx context.Context, q *gen.Queries, c workflows.Copy, at time.Time) error {
	w := c.Workflow
	w.Version = 1
	by := cmp.Or(w.OwnerID, c.By)
	if err := setEnabler(ctx, q, w, by, at); err != nil {
		return err
	}
	confirmer := by
	if w.Workspace() {
		confirmer = workflows.ByUpgrade
	}
	if !c.Confirmed || confirmer == (uuid.UUID{}) {
		return nil
	}
	return q.InsertConfirmation(ctx, gen.InsertConfirmationParams{WorkflowID: w.ID, Version: 1, ConfirmedBy: confirmer, ConfirmedAt: at})
}

// CopyOf implements workflows.Store.
func (s *Store) CopyOf(ctx context.Context, id uuid.UUID) (workflows.CopyState, error) {
	w, err := s.Workflow(ctx, id)
	if err != nil && !errors.Is(err, workflows.ErrNotFound) {
		return workflows.CopyState{}, err
	}
	deleted, delErr := s.q(ctx).CopyDeleted(ctx, id)
	return workflows.CopyState{Workflow: w, Found: err == nil, Deleted: deleted}, delErr
}

// DropHeldCopy implements workflows.Store: a copy only the copy wrote
// (HeldCopyForDrop), which never ran, so no run of it is held, goes as
// Delete takes a workflow, with ev; one that ran, or one a person
// enabled, disabled or wrote a version of meanwhile, stays, and nothing is
// told.
func (s *Store) DropHeldCopy(ctx context.Context, id uuid.UUID, ev workflows.Event) (bool, error) {
	dropped := false
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		if err := q.LockWorkflowRuns(ctx, id); err != nil {
			return err
		}
		if _, err := q.HeldCopyForDrop(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		accounts, err := removeWorkflows(ctx, q, []uuid.UUID{id}, records.HeldScope{})
		if err != nil {
			return err
		}
		dropped = true
		if len(accounts) > 0 {
			tx, _ := pgxbackend.TxFromContext(ctx)
			if err := s.queue.RetireTx(ctx, tx, accounts[0], id); err != nil {
				return err
			}
		}
		return s.tell(ctx, ev)
	})
	return dropped && err == nil, err
}

// EndCopy implements workflows.Store.
func (s *Store) EndCopy(ctx context.Context, id uuid.UUID) error {
	return s.q(ctx).EndCopy(ctx, id)
}

// CopyIDs implements workflows.Store.
func (s *Store) CopyIDs(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).CopyIDs(ctx, gen.CopyIDsParams{After: after, Lim: safecast.IntToInt32(limit)})
}
