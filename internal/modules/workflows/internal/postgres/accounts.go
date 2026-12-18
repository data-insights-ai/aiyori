// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

// The service account a workflow posts as and the places it joined.

import (
	"context"
	"errors"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres/gen"
)

// SetAccount implements workflows.RunStore.
func (s *Store) SetAccount(ctx context.Context, workflowID, accountID uuid.UUID) (uuid.UUID, error) {
	got, err := s.q(ctx).SetAccount(ctx, gen.SetAccountParams{ID: workflowID, AccountID: &accountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.UUID{}, workflows.ErrNotFound
	}
	return orZero(got), err
}

// JoinPlace implements workflows.RunStore: it holds the workflow's row
// while it records the place, so a delete either waits and its job finds
// the place, or committed first and this finds the workflow gone.
func (s *Store) JoinPlace(ctx context.Context, workflowID, accountID, channelID uuid.UUID) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		q := s.q(ctx)
		has, err := q.AccountOfForShare(ctx, workflowID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return workflows.ErrNotFound
		case err != nil:
			return err
		case orZero(has) != accountID:
			return workflows.ErrNotFound
		}
		return q.InsertAccountPlace(ctx, gen.InsertAccountPlaceParams{AccountID: accountID, ChannelID: channelID})
	})
}

// LeavePlace implements workflows.RunStore.
func (s *Store) LeavePlace(ctx context.Context, accountID, channelID uuid.UUID) error {
	return s.q(ctx).DeleteAccountPlace(ctx, gen.DeleteAccountPlaceParams{AccountID: accountID, ChannelID: channelID})
}

// InPlace implements workflows.RunStore with a transaction's advisory
// lock of the workflow in the channel, begun on the pool rather than in
// ctx: fn's own calls, chat's under another login among them, must not
// run inside it.
func (s *Store) InPlace(ctx context.Context, workflowID, channelID uuid.UUID, fn func(context.Context) error) error {
	tx, err := s.pool.Pool().Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := gen.New(tx).LockAccountPlace(ctx, gen.LockAccountPlaceParams{WorkflowID: workflowID, ChannelID: channelID}); err != nil {
		return err
	}
	if err := fn(ctx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// HasAccount implements workflows.RunStore.
func (s *Store) HasAccount(ctx context.Context, workflowID, accountID uuid.UUID) (bool, error) {
	has, err := s.q(ctx).AccountOfForShare(ctx, workflowID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil && orZero(has) == accountID, err
}

// AccountPlaces implements workflows.RunStore.
func (s *Store) AccountPlaces(ctx context.Context, accountID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).AccountPlaces(ctx, accountID)
}

// JoinedIn implements workflows.RunStore.
func (s *Store) JoinedIn(ctx context.Context, channelID uuid.UUID) ([]workflows.Workflow, error) {
	ids, err := s.q(ctx).JoinedIn(ctx, channelID)
	if err != nil {
		return nil, err
	}
	out := make([]workflows.Workflow, 0, len(ids))
	for _, id := range ids {
		w, err := s.Workflow(ctx, id)
		if errors.Is(err, workflows.ErrNotFound) {
			continue // deleted meanwhile: its retirement leaves its places
		}
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, nil
}

// OpenRunsIn implements workflows.RunStore.
func (s *Store) OpenRunsIn(ctx context.Context, workflowID, channelID uuid.UUID) (int, error) {
	n, err := s.q(ctx).CountUnendedRuns(ctx, gen.CountUnendedRunsParams{WorkflowID: workflowID, ChannelID: channelID})
	return int(n), err
}

// RetireAccount implements workflows.RunStore.
func (s *Store) RetireAccount(ctx context.Context, accountID, workflowID uuid.UUID) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		tx, _ := pgxbackend.TxFromContext(ctx)
		return s.queue.RetireTx(ctx, tx, accountID, workflowID)
	})
}
