// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/externalagents"
)

// The store implements the service accounts' port.
var _ externalagents.Store = (*Store)(nil)

// InsertAPIKey implements identity.Store.
func (s *Store) InsertAPIKey(_ context.Context, k identity.APIKey) error {
	defer s.lock()()
	s.data.apiKeys[k.ID] = k
	return nil
}

// APIKeyByID implements identity.Store.
func (s *Store) APIKeyByID(_ context.Context, id uuid.UUID) (identity.APIKey, error) {
	defer s.lock()()
	k, ok := s.data.apiKeys[id]
	return found(k, ok)
}

// APIKeyLimits implements identity.Store.
func (s *Store) APIKeyLimits(_ context.Context, id uuid.UUID) (identity.APIKey, error) {
	defer s.lock()()
	k, ok := s.data.apiKeys[id]
	return found(identity.APIKey{ID: k.ID, UserID: k.UserID, Scopes: k.Scopes, Channels: k.Channels, ExpiresAt: k.ExpiresAt, Revoked: k.Revoked}, ok)
}

// APIKeysOfUser implements identity.Store.
func (s *Store) APIKeysOfUser(_ context.Context, userID uuid.UUID, now time.Time) ([]identity.APIKey, error) {
	defer s.lock()()
	return newestFirst(s.data.apiKeys,
		func(k identity.APIKey) bool { return k.UserID == userID && !k.Revoked && now.Before(k.ExpiresAt) },
		func(k identity.APIKey) time.Time { return k.CreatedAt }), nil
}

// TouchAPIKey implements identity.Store.
func (s *Store) TouchAPIKey(_ context.Context, id uuid.UUID, at time.Time) error {
	defer s.lock()()
	k := s.data.apiKeys[id]
	k.LastUsedAt = &at
	s.data.apiKeys[id] = k
	return nil
}

// RevokeAPIKey implements identity.Store.
func (s *Store) RevokeAPIKey(_ context.Context, id, userID uuid.UUID, at time.Time) error {
	defer s.lock()()
	k, ok := s.data.apiKeys[id]
	if !ok || k.UserID != userID || k.Revoked {
		return identity.ErrNotFound
	}
	k.Revoked = true
	s.data.apiKeys[id] = k
	s.data.endedAt[id] = at
	return nil
}

// RevokeAPIKeysOfUser implements identity.Store.
func (s *Store) RevokeAPIKeysOfUser(_ context.Context, userID uuid.UUID, at time.Time) ([]uuid.UUID, error) {
	defer s.lock()()
	var revoked []uuid.UUID
	for id, k := range s.data.apiKeys {
		if k.UserID == userID && !k.Revoked {
			k.Revoked = true
			s.data.apiKeys[id] = k
			s.data.endedAt[id] = at
			revoked = append(revoked, id)
		}
	}
	return revoked, nil
}

// DeleteRunKey implements identity.Store.
func (s *Store) DeleteRunKey(_ context.Context, runID uuid.UUID) (identity.APIKey, error) {
	defer s.lock()()
	for id, k := range s.data.apiKeys {
		if k.RunID != nil && *k.RunID == runID {
			delete(s.data.apiKeys, id)
			return k, nil
		}
	}
	return identity.APIKey{}, identity.ErrNotFound
}

// DeleteExpiredRunKeys implements identity.Store.
func (s *Store) DeleteExpiredRunKeys(_ context.Context, now time.Time) ([]identity.APIKey, error) {
	defer s.lock()()
	var out []identity.APIKey
	for id, k := range s.data.apiKeys {
		if k.RunID != nil && !now.Before(k.ExpiresAt) {
			delete(s.data.apiKeys, id)
			out = append(out, k)
		}
	}
	return out, nil
}
