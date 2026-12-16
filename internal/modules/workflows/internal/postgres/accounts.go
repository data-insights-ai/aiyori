// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

// The service account a workflow posts as and the places it joined.

import (
	"context"
	"errors"
	"slices"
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

// StoresAccount implements workflows.RunStore.
func (s *Store) StoresAccount(ctx context.Context, accountID uuid.UUID) (bool, error) {
	var stores bool
	err := s.pool.InTx(ctx, func(ctx context.Context) error {
		held, err := s.q(ctx).AccountHoldersForShare(ctx, &accountID)
		stores = slices.ContainsFunc(held, func(id *uuid.UUID) bool { return orZero(id) == accountID })
		return err
	})
	return stores, err
}

// AccountPlaces implements workflows.RunStore.
func (s *Store) AccountPlaces(ctx context.Context, accountID uuid.UUID) ([]uuid.UUID, error) {
	return s.q(ctx).AccountPlaces(ctx, accountID)
}

// RetireAccount implements workflows.RunStore.
func (s *Store) RetireAccount(ctx context.Context, accountID uuid.UUID) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error {
		tx, _ := pgxbackend.TxFromContext(ctx)
		return s.queue.RetireTx(ctx, tx, accountID)
	})
}
