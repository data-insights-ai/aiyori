// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

// The store implements the service accounts' port.
var _ serviceaccounts.Store = (*Store)(nil)

func toAPIKey(k gen.IdentityApiKey) identity.APIKey {
	return identity.APIKey{
		ID: k.ID, UserID: k.UserID, Name: k.Name, SecretHash: k.SecretHash, Scopes: k.Scopes, Channels: k.ChannelIds, CreatedBy: k.CreatedBy,
		CreatedAt: k.CreatedAt, ExpiresAt: k.ExpiresAt, LastUsedAt: k.LastUsedAt, Revoked: k.RevokedAt != nil, RunID: k.RunID,
		ClientID: k.ClientID, OwnerMessageYes: k.OwnerMessageYes,
	}
}

// InsertAPIKey implements identity.Store.
func (s *Store) InsertAPIKey(ctx context.Context, k identity.APIKey) error {
	return s.q(ctx).InsertAPIKey(ctx, gen.InsertAPIKeyParams{
		ID: k.ID, UserID: k.UserID, Name: k.Name, SecretHash: k.SecretHash, Scopes: k.Scopes, ChannelIds: k.Channels,
		CreatedBy: k.CreatedBy, CreatedAt: k.CreatedAt, ExpiresAt: k.ExpiresAt, RunID: k.RunID, ClientID: k.ClientID,
	})
}

// APIKeyByID implements identity.Store.
func (s *Store) APIKeyByID(ctx context.Context, id uuid.UUID) (identity.APIKey, error) {
	k, err := s.q(ctx).APIKeyByID(ctx, id)
	return toAPIKey(k), notFound(err)
}

// APIKeyLimits implements identity.Store.
func (s *Store) APIKeyLimits(ctx context.Context, id uuid.UUID) (identity.APIKey, error) {
	k, err := s.q(ctx).APIKeyLimits(ctx, id)
	return identity.APIKey{
		ID: k.ID, UserID: k.UserID, Scopes: k.Scopes, Channels: k.ChannelIds, ExpiresAt: k.ExpiresAt, Revoked: k.RevokedAt != nil,
	}, notFound(err)
}

// APIKeysOfUser implements identity.Store.
func (s *Store) APIKeysOfUser(ctx context.Context, userID uuid.UUID, now time.Time) ([]identity.APIKey, error) {
	rows, err := s.q(ctx).APIKeysOfUser(ctx, gen.APIKeysOfUserParams{UserID: userID, ExpiresAt: now})
	return mapAll(rows, toAPIKey), err
}

// TouchAPIKey implements identity.Store.
func (s *Store) TouchAPIKey(ctx context.Context, id uuid.UUID, at time.Time) error {
	return s.q(ctx).TouchAPIKey(ctx, gen.TouchAPIKeyParams{ID: id, LastUsedAt: &at})
}

// RevokeAPIKey implements identity.Store.
func (s *Store) RevokeAPIKey(ctx context.Context, id, userID uuid.UUID, at time.Time) error {
	rows, err := s.q(ctx).RevokeAPIKey(ctx, gen.RevokeAPIKeyParams{ID: id, UserID: userID, RevokedAt: &at})
	return one(rows, err, identity.ErrNotFound)
}

// RevokeAPIKeysOfUser implements identity.Store.
func (s *Store) RevokeAPIKeysOfUser(ctx context.Context, userID uuid.UUID, at time.Time) ([]uuid.UUID, error) {
	return s.q(ctx).RevokeAPIKeysOfUser(ctx, gen.RevokeAPIKeysOfUserParams{UserID: userID, RevokedAt: &at})
}

// DeleteRunKey implements identity.Store.
func (s *Store) DeleteRunKey(ctx context.Context, runID uuid.UUID) (identity.APIKey, error) {
	row, err := s.q(ctx).DeleteRunKey(ctx, &runID)
	return identity.APIKey{ID: row.ID, UserID: row.UserID, RunID: &runID}, notFound(err)
}

// DeleteExpiredRunKeys implements identity.Store.
func (s *Store) DeleteExpiredRunKeys(ctx context.Context, now time.Time) ([]identity.APIKey, error) {
	rows, err := s.q(ctx).DeleteExpiredRunKeys(ctx, now)
	return mapAll(rows, func(r gen.DeleteExpiredRunKeysRow) identity.APIKey {
		return identity.APIKey{ID: r.ID, UserID: r.UserID, RunID: r.RunID}
	}), err
}
