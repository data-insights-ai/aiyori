// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"cmp"
	"context"
	"slices"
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

// RevokeGrantsOfClient implements oauth.Store.
func (s *Store) RevokeGrantsOfClient(_ context.Context, id string, at time.Time) ([]identity.APIKey, error) {
	defer s.lock()()
	var out []identity.APIKey
	for keyID, k := range s.data.apiKeys {
		if k.ClientID != nil && *k.ClientID == id && !k.Revoked {
			k.Revoked = true
			s.data.apiKeys[keyID] = k
			s.data.endedAt[keyID] = at
			out = append(out, k)
		}
	}
	return out, nil
}

// GrantsOfClientByOwner implements oauth.Store.
func (s *Store) GrantsOfClientByOwner(_ context.Context, clientID string, owner uuid.UUID, now time.Time) ([]identity.APIKey, error) {
	defer s.lock()()
	var out []identity.APIKey
	for _, k := range s.data.apiKeys {
		u := s.data.users[k.UserID]
		if k.ClientID != nil && *k.ClientID == clientID && u.OwnerID != nil && *u.OwnerID == owner && !k.Revoked && k.ExpiresAt.After(now) {
			out = append(out, k)
		}
	}
	slices.SortFunc(out, func(a, b identity.APIKey) int { return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), a.ID.Compare(b.ID)) })
	return out, nil
}

// SetGrantScopes implements oauth.Store.
func (s *Store) SetGrantScopes(_ context.Context, keyID uuid.UUID, scopes []string) error {
	defer s.lock()()
	k, ok := s.data.apiKeys[keyID]
	if !ok || k.ClientID == nil || k.Revoked {
		return identity.ErrNotFound
	}
	k.Scopes = slices.Clone(scopes)
	s.data.apiKeys[keyID] = k
	return nil
}

// SetGrantOwnerMessageYes implements oauth.Store.
func (s *Store) SetGrantOwnerMessageYes(_ context.Context, keyID uuid.UUID, yes bool) error {
	defer s.lock()()
	k, ok := s.data.apiKeys[keyID]
	if !ok || k.ClientID == nil || k.Revoked {
		return identity.ErrNotFound
	}
	k.OwnerMessageYes = yes
	s.data.apiKeys[keyID] = k
	return nil
}

// RevokeGrant implements oauth.Store.
func (s *Store) RevokeGrant(_ context.Context, keyID uuid.UUID, at time.Time) (identity.APIKey, error) {
	defer s.lock()()
	k, ok := s.data.apiKeys[keyID]
	if !ok || k.ClientID == nil || k.Revoked {
		return identity.APIKey{}, identity.ErrNotFound
	}
	k.Revoked = true
	s.data.apiKeys[keyID] = k
	s.data.endedAt[keyID] = at
	return identity.APIKey{ID: k.ID, UserID: k.UserID, ClientID: k.ClientID, Revoked: true}, nil
}

// LiveGrantsOfUser implements oauth.Store.
func (s *Store) LiveGrantsOfUser(_ context.Context, userID uuid.UUID, now time.Time) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for _, k := range s.data.apiKeys {
		if k.UserID == userID && k.ClientID != nil && !k.Revoked && k.ExpiresAt.After(now) {
			out = append(out, k.ID)
		}
	}
	slices.SortFunc(out, uuid.UUID.Compare)
	return out, nil
}
