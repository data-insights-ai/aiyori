// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

// What legal holds keep of the workflows (docs/explanation/legal-holds.md): every removal of
// runs takes chat.holds shared, reads the holds in its transaction and
// removes only the runs no hold keeps (workflows.run_held). A workflow
// whose runs a hold keeps is deleted as a row no reader sees, with those
// runs, until the purge finds none kept.

import (
	"context"
	"errors"
	"slices"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
)

// holdsIn takes chat.holds shared and reads the holds in force, in q's
// transaction.
func holdsIn(ctx context.Context, q *gen.Queries, held workflows.Holds) (records.HeldScope, error) {
	if held == nil {
		return records.HeldScope{}, workflows.ErrNoHolds
	}
	if err := q.LockHolds(ctx); err != nil {
		return records.HeldScope{}, err
	}
	h, err := held(ctx)
	// A nil list would reach PostgreSQL as NULL, which keeps every run.
	h.Channels, h.Custodians = nonNil(h.Channels), nonNil(h.Custodians)
	return h, err
}

// removeWorkflows deletes the runs of ids that no hold keeps, then the
// workflows: for good where no run is left, as deleted where a hold
// keeps some, whose open runs end as canceled: they would otherwise wait
// for ever, and the round closes what their steps left open. It returns
// the accounts of the workflows that had one.
func removeWorkflows(ctx context.Context, q *gen.Queries, ids []uuid.UUID, h records.HeldScope) ([]uuid.UUID, error) {
	// A copy goes for good only with its source (ADR 0037, copies).
	if err := q.BuryCopies(ctx, ids); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if err := dropConfirmations(ctx, q, id); err != nil {
			return nil, err
		}
	}
	unheld := gen.DeleteUnheldRunsParams{WorkflowIds: ids, HeldChannels: h.Channels, Custodians: h.Custodians}
	if _, err := q.DeleteUnheldRuns(ctx, unheld); err != nil {
		return nil, err
	}
	kept, err := q.KeptWorkflows(ctx, ids)
	if err != nil {
		return nil, err
	}
	var accounts []uuid.UUID
	if len(kept) > 0 {
		held, err := q.SetDeleted(ctx, kept)
		if err != nil {
			return nil, err
		}
		if err := q.CancelOpenRuns(ctx, kept); err != nil {
			return nil, err
		}
		accounts = append(accounts, nonNilIDs(held)...)
	}
	for _, id := range ids {
		if slices.Contains(kept, id) {
			continue
		}
		account, err := q.DeleteWorkflow(ctx, id)
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, nonNilIDs([]*uuid.UUID{account})...)
	}
	return accounts, nil
}

func nonNilIDs(ids []*uuid.UUID) []uuid.UUID {
	var out []uuid.UUID
	for _, id := range ids {
		if id != nil {
			out = append(out, *id)
		}
	}
	return out
}

// Delete implements workflows.Store: under chat.holds shared, the runs
// no hold keeps go, and the workflow with them, or as deleted while a
// hold keeps some of its runs. Its account is retired either way.
func (s *Store) Delete(ctx context.Context, id uuid.UUID, held workflows.Holds, ev workflows.Event) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		h, err := holdsIn(ctx, q, held)
		if err != nil {
			return err
		}
		if err := q.LockWorkflowRuns(ctx, id); err != nil {
			return err
		}
		return s.inTx(ctx, func(q *gen.Queries) error {
			if _, err := q.WorkflowForUpdate(ctx, id); errors.Is(err, pgx.ErrNoRows) {
				return workflows.ErrNotFound
			} else if err != nil {
				return err
			}
			accounts, err := removeWorkflows(ctx, q, []uuid.UUID{id}, h)
			if err != nil || len(accounts) == 0 {
				return err
			}
			tx, _ := pgxbackend.TxFromContext(ctx)
			return s.queue.RetireTx(ctx, tx, accounts[0], id)
		}, ev)
	})
}

// deleteOwn deletes a person's own workflows for their erasure, as
// Delete does each: they have no account to retire, and only the person
// heard of them.
func deleteOwn(ctx context.Context, q *gen.Queries, userID uuid.UUID, h records.HeldScope) ([]workflows.Workflow, error) {
	own, err := q.PersonWorkflows(ctx, &userID)
	if err != nil || len(own) == 0 {
		return nil, err
	}
	ids := make([]uuid.UUID, len(own))
	out := make([]workflows.Workflow, len(own))
	for i, r := range own {
		ids[i] = r.ID
		out[i] = workflows.Workflow{ID: r.ID, Scope: workflows.ScopePerson, OwnerID: userID, Version: int(r.Version)}
	}
	_, err = removeWorkflows(ctx, q, ids, h)
	return out, err
}

// PurgeDeleted implements workflows.RunStore: of a page of deleted
// workflows that a hold kept, those go whose runs no hold keeps now.
func (s *Store) PurgeDeleted(ctx context.Context, held workflows.Holds, after uuid.UUID, limit int) (int, uuid.UUID, error) {
	var n int64
	var next uuid.UUID
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		h, err := holdsIn(ctx, q, held)
		if err != nil {
			return err
		}
		ids, err := q.DeletedWorkflows(ctx, gen.DeletedWorkflowsParams{After: after, Lim: safecast.IntToInt32(limit)})
		if err != nil || len(ids) == 0 {
			return err
		}
		if len(ids) == limit {
			next = ids[len(ids)-1]
		}
		for _, id := range ids {
			if err := q.LockWorkflowRuns(ctx, id); err != nil {
				return err
			}
		}
		unheld := gen.DeleteUnheldRunsParams{WorkflowIds: ids, HeldChannels: h.Channels, Custodians: h.Custodians}
		if _, err := q.DeleteUnheldRuns(ctx, unheld); err != nil {
			return err
		}
		n, err = q.DeleteUnkept(ctx, ids)
		return err
	})
	if err != nil {
		return 0, uuid.UUID{}, err
	}
	return int(n), next, nil
}
