// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
)

var _ emergency.Store = (*Store)(nil)

// EmergencyAccounts implements identity.Store.
func (s *Store) EmergencyAccounts(ctx context.Context) ([]uuid.UUID, error) {
	return s.q(ctx).EmergencyAccounts(ctx)
}

// DeleteEmergencyAccount implements identity.Store.
func (s *Store) DeleteEmergencyAccount(ctx context.Context, userID uuid.UUID) error {
	return s.q(ctx).DeleteEmergencyAccountOf(ctx, userID)
}

// SetEmergencyAccounts implements emergency.Store; only inside InTx, so
// the list is replaced at once.
func (s *Store) SetEmergencyAccounts(ctx context.Context, ids []uuid.UUID, at time.Time) error {
	if err := s.q(ctx).ClearEmergencyAccounts(ctx); err != nil {
		return err
	}
	for i, id := range ids {
		// A microsecond apart, as Postgres keeps them, so the list keeps
		// its order.
		apart := at.Add(time.Duration(i) * time.Microsecond)
		if err := s.q(ctx).InsertEmergencyAccount(ctx, gen.InsertEmergencyAccountParams{UserID: id, CreatedAt: apart}); err != nil {
			return fmt.Errorf("insert %s: %w", id, err)
		}
	}
	return nil
}

// SSOOnlyEffect implements emergency.Store.
func (s *Store) SSOOnlyEffect(ctx context.Context, now time.Time) (emergency.Effect, error) {
	r, err := s.q(ctx).SSOOnlyEffect(ctx, now)
	return emergency.Effect{Sessions: int(r.Sessions), Passkeys: int(r.Passkeys), Invitations: int(r.Invitations), UnlinkedMembers: int(r.UnlinkedMembers)}, err
}

// LockPasskeys implements identity.Store.
func (s *Store) LockPasskeys(ctx context.Context) error {
	_, err := s.q(ctx).LockPasskeys(ctx)
	return err
}

// LockPasskeysOf implements identity.Store.
func (s *Store) LockPasskeysOf(ctx context.Context, userID uuid.UUID) error {
	_, err := s.q(ctx).LockPasskeysOf(ctx, userID)
	return err
}

// EndPasskeySessionsOutside implements identity.Store.
func (s *Store) EndPasskeySessionsOutside(ctx context.Context, at time.Time) ([]identity.Session, error) {
	rows, err := s.q(ctx).EndPasskeySessionsOutside(ctx, &at)
	return mapAll(rows, func(r gen.EndPasskeySessionsOutsideRow) identity.Session { return ended(r.ID, r.UserID) }), err
}

// DeletePasskeysOutside implements identity.Store.
func (s *Store) DeletePasskeysOutside(ctx context.Context) ([]uuid.UUID, error) {
	return s.q(ctx).DeletePasskeysOutside(ctx)
}

// RevokeInvitesUnderSSOOnly implements identity.Store.
func (s *Store) RevokeInvitesUnderSSOOnly(ctx context.Context, at time.Time) (int, error) {
	n, err := s.q(ctx).RevokeInvitesUnderSSOOnly(ctx, &at)
	return int(n), err
}
