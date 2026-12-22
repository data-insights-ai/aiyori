// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"bytes"
	"cmp"
	"context"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/oauth"
)

// The store implements the OAuth part's port.
var _ oauth.Store = (*Store)(nil)

// oauthData are the protocol's tables, like the migration's.
type oauthData struct {
	clients  map[string]identity.OAuthClient
	requests map[uuid.UUID]oauth.Request
	// tokens and families are by their hash, as a string.
	tokens   map[string]identity.OAuthToken
	families map[string]identity.OAuthRefreshFamily
	owner    map[uuid.UUID]identity.OwnerAccess
}

func newOAuthData() oauthData {
	return oauthData{
		clients: map[string]identity.OAuthClient{}, requests: map[uuid.UUID]oauth.Request{},
		tokens: map[string]identity.OAuthToken{}, families: map[string]identity.OAuthRefreshFamily{}, owner: map[uuid.UUID]identity.OwnerAccess{},
	}
}

func (d oauthData) clone() oauthData {
	return oauthData{clients: maps.Clone(d.clients), requests: maps.Clone(d.requests), tokens: maps.Clone(d.tokens), families: maps.Clone(d.families),
		owner: maps.Clone(d.owner),
	}
}

// OAuthClientByID implements identity.Store.
func (s *Store) OAuthClientByID(_ context.Context, id string) (identity.OAuthClient, error) {
	defer s.lock()()
	c, ok := s.data.oauth.clients[id]
	return found(c, ok)
}

// OAuthClientsByIDs implements identity.Store.
func (s *Store) OAuthClientsByIDs(_ context.Context, ids []string) ([]identity.OAuthClient, error) {
	defer s.lock()()
	var out []identity.OAuthClient
	for _, id := range ids {
		if c, ok := s.data.oauth.clients[id]; ok {
			out = append(out, c)
		}
	}
	return out, nil
}

// SaveOAuthClient implements oauth.Store: a metadata client read again
// is updated, nothing else is changed.
func (s *Store) SaveOAuthClient(_ context.Context, c identity.OAuthClient) error {
	defer s.lock()()
	old, ok := s.data.oauth.clients[c.ID]
	switch {
	case ok && (old.Source != identity.OAuthSourceMetadata || c.Source != identity.OAuthSourceMetadata):
		return nil
	case ok:
		old.Name, old.RedirectURIs, old.FetchedAt = c.Name, c.RedirectURIs, c.FetchedAt
		s.data.oauth.clients[c.ID] = old
	default:
		c.GrantedAt, c.DeletedAt = nil, nil
		s.data.oauth.clients[c.ID] = c
	}
	return nil
}

// InsertOAuthClient implements oauth.Store.
func (s *Store) InsertOAuthClient(_ context.Context, c identity.OAuthClient) error {
	defer s.lock()()
	if _, ok := s.data.oauth.clients[c.ID]; ok {
		return identity.ErrConflict
	}
	c.Source, c.FetchedAt, c.GrantedAt, c.DeletedAt = identity.OAuthSourceRegistered, c.CreatedAt, nil, nil
	s.data.oauth.clients[c.ID] = c
	return nil
}

// UpdateRegisteredOAuthClient implements oauth.Store.
func (s *Store) UpdateRegisteredOAuthClient(_ context.Context, c identity.OAuthClient) error {
	defer s.lock()()
	old, ok := s.data.oauth.clients[c.ID]
	if !ok || old.Source != identity.OAuthSourceRegistered || old.DeletedAt != nil {
		return identity.ErrNotFound
	}
	old.Name, old.RedirectURIs = c.Name, c.RedirectURIs
	s.data.oauth.clients[c.ID] = old
	return nil
}

// DeleteRegisteredOAuthClient implements oauth.Store.
func (s *Store) DeleteRegisteredOAuthClient(_ context.Context, id string, at time.Time) error {
	defer s.lock()()
	old, ok := s.data.oauth.clients[id]
	if !ok || old.Source != identity.OAuthSourceRegistered || old.DeletedAt != nil {
		return identity.ErrNotFound
	}
	old.DeletedAt = &at
	s.data.oauth.clients[id] = old
	return nil
}

// RegisteredOAuthClients implements oauth.Store.
func (s *Store) RegisteredOAuthClients(_ context.Context) ([]identity.OAuthClient, error) {
	defer s.lock()()
	var out []identity.OAuthClient
	for _, c := range s.data.oauth.clients {
		if c.Source == identity.OAuthSourceRegistered && c.DeletedAt == nil {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b identity.OAuthClient) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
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

// MarkOAuthClientGranted implements oauth.Store.
func (s *Store) MarkOAuthClientGranted(_ context.Context, id string, at time.Time) error {
	defer s.lock()()
	if c, ok := s.data.oauth.clients[id]; ok && c.GrantedAt == nil {
		c.GrantedAt = &at
		s.data.oauth.clients[id] = c
	}
	return nil
}

// DeleteUnclaimedOAuthClients implements oauth.Store.
func (s *Store) DeleteUnclaimedOAuthClients(_ context.Context, before time.Time) (int64, error) {
	defer s.lock()()
	var n int64
	for id, c := range s.data.oauth.clients {
		if c.Source != identity.OAuthSourceRegistered && c.GrantedAt == nil && !c.CreatedAt.After(before) {
			delete(s.data.oauth.clients, id)
			n++
		}
	}
	return n, nil
}

// InsertOAuthRequest implements oauth.Store.
func (s *Store) InsertOAuthRequest(_ context.Context, r oauth.Request) error {
	defer s.lock()()
	if _, ok := s.data.oauth.clients[r.ClientID]; !ok {
		return identity.ErrNotFound // the foreign key
	}
	s.data.oauth.requests[r.ID] = r
	return nil
}

// OAuthRequestByID implements oauth.Store.
func (s *Store) OAuthRequestByID(_ context.Context, id uuid.UUID) (oauth.Request, error) {
	defer s.lock()()
	r, ok := s.data.oauth.requests[id]
	return found(r, ok)
}

// ApproveOAuthRequest implements oauth.Store.
func (s *Store) ApproveOAuthRequest(_ context.Context, id, keyID uuid.UUID, codeHash []byte, codeExpires, now time.Time) error {
	defer s.lock()()
	r, ok := s.data.oauth.requests[id]
	if !ok || r.CodeHash != nil || r.UsedAt != nil || !r.ExpiresAt.After(now) {
		return identity.ErrNotFound
	}
	r.KeyID, r.CodeHash, r.ExpiresAt = &keyID, codeHash, codeExpires
	s.data.oauth.requests[id] = r
	return nil
}

// DeleteOAuthRequest implements oauth.Store.
func (s *Store) DeleteOAuthRequest(_ context.Context, id uuid.UUID) error {
	defer s.lock()()
	r, ok := s.data.oauth.requests[id]
	if !ok || r.CodeHash != nil {
		return identity.ErrNotFound
	}
	delete(s.data.oauth.requests, id)
	return nil
}

// OAuthRequestByCode implements oauth.Store.
func (s *Store) OAuthRequestByCode(_ context.Context, hash []byte) (oauth.Request, error) {
	defer s.lock()()
	for _, r := range s.data.oauth.requests {
		if r.CodeHash != nil && bytes.Equal(r.CodeHash, hash) {
			return r, nil
		}
	}
	return oauth.Request{}, identity.ErrNotFound
}

// UseOAuthRequest implements oauth.Store.
func (s *Store) UseOAuthRequest(_ context.Context, id uuid.UUID, at time.Time) error {
	defer s.lock()()
	r, ok := s.data.oauth.requests[id]
	if !ok || r.UsedAt != nil {
		return identity.ErrNotFound
	}
	r.UsedAt = &at
	s.data.oauth.requests[id] = r
	return nil
}

// DeleteExpiredOAuthRequests implements oauth.Store.
func (s *Store) DeleteExpiredOAuthRequests(_ context.Context, now time.Time) (int64, error) {
	defer s.lock()()
	var n int64
	for id, r := range s.data.oauth.requests {
		if !r.ExpiresAt.After(now) {
			delete(s.data.oauth.requests, id)
			n++
		}
	}
	return n, nil
}

// InsertOAuthToken implements oauth.Store.
func (s *Store) InsertOAuthToken(_ context.Context, t identity.OAuthToken) error {
	defer s.lock()()
	if _, ok := s.data.oauth.tokens[string(t.Hash)]; ok {
		return identity.ErrConflict
	}
	s.data.oauth.tokens[string(t.Hash)] = t
	return nil
}

// OAuthTokenByHash implements identity.Store.
func (s *Store) OAuthTokenByHash(_ context.Context, hash []byte) (identity.OAuthToken, error) {
	defer s.lock()()
	t, ok := s.data.oauth.tokens[string(hash)]
	return found(t, ok)
}

// InsertOAuthRefreshFamily implements oauth.Store.
func (s *Store) InsertOAuthRefreshFamily(_ context.Context, f identity.OAuthRefreshFamily) error {
	defer s.lock()()
	if _, ok := s.data.oauth.families[string(f.Hash)]; ok {
		return identity.ErrConflict
	}
	s.data.oauth.families[string(f.Hash)] = f
	return nil
}

// OAuthRefreshFamilyByHash implements oauth.Store.
func (s *Store) OAuthRefreshFamilyByHash(_ context.Context, hash []byte) (identity.OAuthRefreshFamily, error) {
	defer s.lock()()
	f, ok := s.data.oauth.families[string(hash)]
	return found(f, ok)
}

// RotateOAuthRefreshFamily implements oauth.Store.
func (s *Store) RotateOAuthRefreshFamily(_ context.Context, hash, current []byte, at time.Time, next, successor []byte) error {
	defer s.lock()()
	f, ok := s.data.oauth.families[string(hash)]
	if !ok || !bytes.Equal(f.CurrentHash, current) {
		return identity.ErrNotFound
	}
	f.PreviousHash, f.PreviousUsedAt, f.Successor, f.CurrentHash = current, &at, successor, next
	s.data.oauth.families[string(hash)] = f
	return nil
}

// ClearOAuthRefreshPrevious implements oauth.Store.
func (s *Store) ClearOAuthRefreshPrevious(_ context.Context, before time.Time) (int64, error) {
	defer s.lock()()
	var n int64
	for hash, f := range s.data.oauth.families {
		if f.PreviousUsedAt != nil && f.PreviousUsedAt.Before(before) {
			f.PreviousHash, f.PreviousUsedAt, f.Successor = nil, nil, nil
			s.data.oauth.families[hash] = f
			n++
		}
	}
	return n, nil
}

// DeleteExpiredOAuthRefreshFamilies implements oauth.Store.
func (s *Store) DeleteExpiredOAuthRefreshFamilies(_ context.Context, now time.Time) ([]uuid.UUID, error) {
	defer s.lock()()
	var keys []uuid.UUID
	for hash, f := range s.data.oauth.families {
		if !f.ExpiresAt.After(now) {
			delete(s.data.oauth.families, hash)
			keys = append(keys, f.KeyID)
		}
	}
	return keys, nil
}

// DeleteOAuthTokensOfKey implements oauth.Store.
func (s *Store) DeleteOAuthTokensOfKey(_ context.Context, keyID uuid.UUID) error {
	defer s.lock()()
	maps.DeleteFunc(s.data.oauth.tokens, func(_ string, t identity.OAuthToken) bool { return t.KeyID == keyID })
	maps.DeleteFunc(s.data.oauth.families, func(_ string, f identity.OAuthRefreshFamily) bool { return f.KeyID == keyID })
	return nil
}

// DeleteExpiredOAuthTokens implements oauth.Store.
func (s *Store) DeleteExpiredOAuthTokens(_ context.Context, now time.Time) (int64, error) {
	defer s.lock()()
	var n int64
	for hash, t := range s.data.oauth.tokens {
		if !t.ExpiresAt.After(now) {
			delete(s.data.oauth.tokens, hash)
			n++
		}
	}
	return n, nil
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
