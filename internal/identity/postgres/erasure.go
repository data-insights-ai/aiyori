// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
)

// The store implements the records' port.
var _ records.Store = (*Store)(nil)

// EraseUser implements identity.Store. The caller runs it in a
// transaction (InTx), so the account ends at once or not at all.
func (s *Store) EraseUser(ctx context.Context, id uuid.UUID, at time.Time) ([]uuid.UUID, error) {
	q := s.q(ctx)
	// The invitations first: they are found by the address the tombstone drops.
	for _, del := range []func(context.Context, uuid.UUID) error{
		q.DeleteInvitesTo, q.DeletePasskeysOf, q.DeleteSessionsOf, q.DeleteAPIKeysOf, q.DeleteProfileOf, q.DeletePreferencesOf,
		q.DeleteSignOnLinksOf, q.DeleteEmergencyAccountOf, q.DeleteManagedAccount, q.DeleteAccountNoticesOf,
	} {
		if err := del(ctx, id); err != nil {
			return nil, err
		}
	}
	released, err := s.q(ctx).ReleaseOwnedAccounts(ctx, gen.ReleaseOwnedAccountsParams{At: at, OwnerID: &id})
	if err != nil {
		return nil, err
	}
	rows, err := s.q(ctx).TombstoneUser(ctx, gen.TombstoneUserParams{At: at, ID: id})
	return released, one(rows, err, identity.ErrNotFound)
}

// Erased implements identity.Store.
func (s *Store) Erased(ctx context.Context, id uuid.UUID) (bool, error) {
	erased, err := s.q(ctx).Erased(ctx, id)
	return erased, notFound(err)
}

// ErasedIDs implements identity.Store.
func (s *Store) ErasedIDs(ctx context.Context) ([]uuid.UUID, error) {
	return s.q(ctx).ErasedUserIDs(ctx)
}

// ErasedIDsAfter implements identity.Store.
func (s *Store) ErasedIDsAfter(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return s.q(ctx).ErasedUserIDsAfter(ctx, gen.ErasedUserIDsAfterParams{After: after, RowLimit: safecast.IntToInt32(limit)})
}

// DeleteEndedAccess implements records.Store.
func (s *Store) DeleteEndedAccess(ctx context.Context, before, idleBefore time.Time, limit int) (int, error) {
	q, most := s.q(ctx), safecast.IntToInt32(limit)
	sessions, err := q.DeleteEndedSessions(ctx, gen.DeleteEndedSessionsParams{Before: before, IdleBefore: idleBefore, RowLimit: most})
	if err != nil {
		return 0, fmt.Errorf("delete ended sessions: %w", err)
	}
	keys, err := q.DeleteEndedAPIKeys(ctx, gen.DeleteEndedAPIKeysParams{Before: before, RowLimit: most})
	if err != nil {
		return int(sessions), fmt.Errorf("delete ended API keys: %w", err)
	}
	invites, err := q.DeleteEndedInvites(ctx, gen.DeleteEndedInvitesParams{Before: before, RowLimit: most})
	if err != nil {
		return int(sessions + keys), fmt.Errorf("delete ended invitations: %w", err)
	}
	return int(sessions + keys + invites), nil
}
