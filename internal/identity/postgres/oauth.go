// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/oauth"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/maybe"
)

// The store implements the OAuth part's port.
var _ oauth.Store = (*Store)(nil)

func toOAuthClient(c gen.IdentityOauthClient) identity.OAuthClient {
	return identity.OAuthClient{
		ID: c.ID, Source: identity.OAuthSource(c.Source), Name: c.Name, RedirectURIs: c.RedirectUris, SecretHash: c.SecretHash,
		CreatedAt: c.CreatedAt, FetchedAt: c.FetchedAt, GrantedAt: c.GrantedAt, DeletedAt: c.DeletedAt,
	}
}

// OAuthClientByID implements identity.Store.
func (s *Store) OAuthClientByID(ctx context.Context, id string) (identity.OAuthClient, error) {
	c, err := s.q(ctx).OAuthClientByID(ctx, id)
	return toOAuthClient(c), notFound(err)
}

// OAuthClientsByIDs implements identity.Store.
func (s *Store) OAuthClientsByIDs(ctx context.Context, ids []string) ([]identity.OAuthClient, error) {
	rows, err := s.q(ctx).OAuthClientsByIDs(ctx, ids)
	return mapAll(rows, toOAuthClient), err
}

// SaveOAuthClient implements oauth.Store.
func (s *Store) SaveOAuthClient(ctx context.Context, c identity.OAuthClient) error {
	return s.q(ctx).SaveOAuthClient(ctx, gen.SaveOAuthClientParams{
		ID: c.ID, Source: string(c.Source), Name: c.Name, RedirectUris: c.RedirectURIs, SecretHash: c.SecretHash,
		CreatedAt: c.CreatedAt, FetchedAt: c.FetchedAt,
	})
}

// InsertOAuthClient implements oauth.Store.
func (s *Store) InsertOAuthClient(ctx context.Context, c identity.OAuthClient) error {
	return s.q(ctx).InsertOAuthClient(ctx, gen.InsertOAuthClientParams{
		ID: c.ID, Name: c.Name, RedirectUris: c.RedirectURIs, SecretHash: c.SecretHash, CreatedAt: c.CreatedAt,
	})
}

// UpdateRegisteredOAuthClient implements oauth.Store.
func (s *Store) UpdateRegisteredOAuthClient(ctx context.Context, c identity.OAuthClient) error {
	rows, err := s.q(ctx).UpdateRegisteredOAuthClient(ctx, gen.UpdateRegisteredOAuthClientParams{
		ID: c.ID, Name: c.Name, RedirectUris: c.RedirectURIs,
	})
	return one(rows, err, identity.ErrNotFound)
}

// DeleteRegisteredOAuthClient implements oauth.Store.
func (s *Store) DeleteRegisteredOAuthClient(ctx context.Context, id string, at time.Time) error {
	rows, err := s.q(ctx).DeleteRegisteredOAuthClient(ctx, gen.DeleteRegisteredOAuthClientParams{ID: id, DeletedAt: &at})
	return one(rows, err, identity.ErrNotFound)
}

// RegisteredOAuthClients implements oauth.Store.
func (s *Store) RegisteredOAuthClients(ctx context.Context) ([]identity.OAuthClient, error) {
	rows, err := s.q(ctx).RegisteredOAuthClients(ctx)
	return mapAll(rows, toOAuthClient), err
}

// RevokeGrantsOfClient implements oauth.Store.
func (s *Store) RevokeGrantsOfClient(ctx context.Context, id string, at time.Time) ([]identity.APIKey, error) {
	rows, err := s.q(ctx).RevokeGrantsOfClient(ctx, gen.RevokeGrantsOfClientParams{ClientID: &id, RevokedAt: &at})
	return mapAll(rows, func(r gen.RevokeGrantsOfClientRow) identity.APIKey {
		return identity.APIKey{ID: r.ID, UserID: r.UserID, ClientID: &id, Revoked: true}
	}), err
}

// MarkOAuthClientGranted implements oauth.Store.
func (s *Store) MarkOAuthClientGranted(ctx context.Context, id string, at time.Time) error {
	return s.q(ctx).MarkOAuthClientGranted(ctx, gen.MarkOAuthClientGrantedParams{ID: id, GrantedAt: &at})
}

// DeleteUnclaimedOAuthClients implements oauth.Store.
func (s *Store) DeleteUnclaimedOAuthClients(ctx context.Context, before time.Time) (int64, error) {
	return s.q(ctx).DeleteUnclaimedOAuthClients(ctx, before)
}

func toOAuthRequest(r gen.IdentityOauthRequest) oauth.Request {
	return oauth.Request{
		ID: r.ID, ClientID: r.ClientID, UserID: r.UserID, RedirectURI: r.RedirectUri, Scopes: r.Scopes, State: maybe.Value(r.State),
		CodeChallenge: r.CodeChallenge, CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, KeyID: r.KeyID, CodeHash: r.CodeHash, UsedAt: r.UsedAt,
	}
}

// InsertOAuthRequest implements oauth.Store.
func (s *Store) InsertOAuthRequest(ctx context.Context, r oauth.Request) error {
	return s.q(ctx).InsertOAuthRequest(ctx, gen.InsertOAuthRequestParams{
		ID: r.ID, ClientID: r.ClientID, UserID: r.UserID, RedirectUri: r.RedirectURI, Scopes: r.Scopes, State: optionalText(r.State),
		CodeChallenge: r.CodeChallenge, CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt,
	})
}

// OAuthRequestByID implements oauth.Store.
func (s *Store) OAuthRequestByID(ctx context.Context, id uuid.UUID) (oauth.Request, error) {
	r, err := s.q(ctx).OAuthRequestByID(ctx, id)
	return toOAuthRequest(r), notFound(err)
}

// ApproveOAuthRequest implements oauth.Store.
func (s *Store) ApproveOAuthRequest(ctx context.Context, id, keyID uuid.UUID, codeHash []byte, codeExpires, now time.Time) error {
	rows, err := s.q(ctx).ApproveOAuthRequest(ctx, gen.ApproveOAuthRequestParams{
		ID: id, KeyID: &keyID, CodeHash: codeHash, CodeExpiresAt: codeExpires, Now: now,
	})
	return one(rows, err, identity.ErrNotFound)
}

// DeleteOAuthRequest implements oauth.Store.
func (s *Store) DeleteOAuthRequest(ctx context.Context, id uuid.UUID) error {
	rows, err := s.q(ctx).DeleteOAuthRequest(ctx, id)
	return one(rows, err, identity.ErrNotFound)
}

// OAuthRequestByCode implements oauth.Store.
func (s *Store) OAuthRequestByCode(ctx context.Context, hash []byte) (oauth.Request, error) {
	r, err := s.q(ctx).OAuthRequestByCode(ctx, hash)
	return toOAuthRequest(r), notFound(err)
}

// UseOAuthRequest implements oauth.Store.
func (s *Store) UseOAuthRequest(ctx context.Context, id uuid.UUID, at time.Time) error {
	rows, err := s.q(ctx).UseOAuthRequest(ctx, gen.UseOAuthRequestParams{ID: id, UsedAt: &at})
	return one(rows, err, identity.ErrNotFound)
}

// DeleteExpiredOAuthRequests implements oauth.Store.
func (s *Store) DeleteExpiredOAuthRequests(ctx context.Context, now time.Time) (int64, error) {
	return s.q(ctx).DeleteExpiredOAuthRequests(ctx, now)
}

// InsertOAuthToken implements oauth.Store.
func (s *Store) InsertOAuthToken(ctx context.Context, t identity.OAuthToken) error {
	return s.q(ctx).InsertOAuthToken(ctx, gen.InsertOAuthTokenParams{
		Hash: t.Hash, KeyID: t.KeyID, ClientID: t.ClientID, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt,
	})
}

// OAuthTokenByHash implements identity.Store.
func (s *Store) OAuthTokenByHash(ctx context.Context, hash []byte) (identity.OAuthToken, error) {
	t, err := s.q(ctx).OAuthTokenByHash(ctx, hash)
	return identity.OAuthToken{
		Hash: t.Hash, KeyID: t.KeyID, ClientID: t.ClientID, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt,
	}, notFound(err)
}

// InsertOAuthRefreshFamily implements oauth.Store.
func (s *Store) InsertOAuthRefreshFamily(ctx context.Context, f identity.OAuthRefreshFamily) error {
	return s.q(ctx).InsertOAuthRefreshFamily(ctx, gen.InsertOAuthRefreshFamilyParams{
		Hash: f.Hash, KeyID: f.KeyID, ClientID: f.ClientID, CreatedAt: f.CreatedAt, ExpiresAt: f.ExpiresAt, CurrentHash: f.CurrentHash,
	})
}

// OAuthRefreshFamilyByHash implements oauth.Store.
func (s *Store) OAuthRefreshFamilyByHash(ctx context.Context, hash []byte) (identity.OAuthRefreshFamily, error) {
	f, err := s.q(ctx).OAuthRefreshFamilyByHash(ctx, hash)
	return identity.OAuthRefreshFamily(f), notFound(err)
}

// RotateOAuthRefreshFamily implements oauth.Store.
func (s *Store) RotateOAuthRefreshFamily(ctx context.Context, hash, current []byte, at time.Time, next, successor []byte) error {
	rows, err := s.q(ctx).RotateOAuthRefreshFamily(ctx, gen.RotateOAuthRefreshFamilyParams{
		Hash: hash, CurrentHash: current, UsedAt: &at, NextHash: next, Successor: successor,
	})
	return one(rows, err, identity.ErrNotFound)
}

// ClearOAuthRefreshPrevious implements oauth.Store.
func (s *Store) ClearOAuthRefreshPrevious(ctx context.Context, before time.Time) (int64, error) {
	return s.q(ctx).ClearOAuthRefreshPrevious(ctx, &before)
}

// DeleteExpiredOAuthRefreshFamilies implements oauth.Store.
func (s *Store) DeleteExpiredOAuthRefreshFamilies(ctx context.Context, now time.Time) ([]uuid.UUID, error) {
	return s.q(ctx).DeleteExpiredOAuthRefreshFamilies(ctx, now)
}

// DeleteOAuthTokensOfKey implements oauth.Store.
func (s *Store) DeleteOAuthTokensOfKey(ctx context.Context, keyID uuid.UUID) error {
	return s.q(ctx).DeleteOAuthTokensOfKey(ctx, keyID)
}

// DeleteExpiredOAuthTokens implements oauth.Store.
func (s *Store) DeleteExpiredOAuthTokens(ctx context.Context, now time.Time) (int64, error) {
	return s.q(ctx).DeleteExpiredOAuthTokens(ctx, now)
}

// GrantsOfClientByOwner implements oauth.Store.
func (s *Store) GrantsOfClientByOwner(ctx context.Context, clientID string, owner uuid.UUID, now time.Time) ([]identity.APIKey, error) {
	rows, err := s.q(ctx).GrantsOfClientByOwner(ctx, gen.GrantsOfClientByOwnerParams{ClientID: &clientID, OwnerID: &owner, ExpiresAt: now})
	return mapAll(rows, toAPIKey), err
}

// SetGrantScopes implements oauth.Store.
func (s *Store) SetGrantScopes(ctx context.Context, keyID uuid.UUID, scopes []string) error {
	rows, err := s.q(ctx).SetGrantScopes(ctx, gen.SetGrantScopesParams{ID: keyID, Scopes: scopes})
	return one(rows, err, identity.ErrNotFound)
}

// SetGrantOwnerMessageYes implements oauth.Store.
func (s *Store) SetGrantOwnerMessageYes(ctx context.Context, keyID uuid.UUID, yes bool) error {
	rows, err := s.q(ctx).SetGrantOwnerMessageYes(ctx, gen.SetGrantOwnerMessageYesParams{ID: keyID, OwnerMessageYes: yes})
	return one(rows, err, identity.ErrNotFound)
}

// RevokeGrant implements oauth.Store.
func (s *Store) RevokeGrant(ctx context.Context, keyID uuid.UUID, at time.Time) (identity.APIKey, error) {
	r, err := s.q(ctx).RevokeGrant(ctx, gen.RevokeGrantParams{ID: keyID, RevokedAt: &at})
	return identity.APIKey{ID: r.ID, UserID: r.UserID, ClientID: r.ClientID, Revoked: true}, notFound(err)
}

// LiveGrantsOfUser implements oauth.Store.
func (s *Store) LiveGrantsOfUser(ctx context.Context, userID uuid.UUID, now time.Time) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).LiveGrantsOfUser(ctx, gen.LiveGrantsOfUserParams{UserID: userID, ExpiresAt: now})
	return mapAll(rows, func(r gen.LiveGrantsOfUserRow) uuid.UUID { return r.ID }), err
}

func toOwnerAccess(a gen.IdentityOauthOwnerAccess) identity.OwnerAccess {
	return identity.OwnerAccess{
		ID: a.ID, KeyID: a.KeyID, OwnerID: a.OwnerID, Kind: identity.OwnerAccessKind(a.Kind), Scopes: a.Scopes, Channels: a.ChannelIds,
		Reason: maybe.Value(a.Reason), ChannelID: a.ChannelID, MessageID: a.MessageID, State: identity.OwnerAccessState(a.State),
		CreatedAt: a.CreatedAt, DecidedAt: a.DecidedAt, Until: a.Until,
	}
}

// InsertOwnerAccess implements oauth.Store.
func (s *Store) InsertOwnerAccess(ctx context.Context, a identity.OwnerAccess) error {
	return s.q(ctx).InsertOwnerAccess(ctx, gen.InsertOwnerAccessParams{
		ID: a.ID, KeyID: a.KeyID, OwnerID: a.OwnerID, Kind: string(a.Kind), Scopes: a.Scopes, ChannelIds: a.Channels,
		Reason: optionalText(a.Reason), ChannelID: a.ChannelID, MessageID: a.MessageID, State: string(a.State),
		CreatedAt: a.CreatedAt, DecidedAt: a.DecidedAt, Until: a.Until,
	})
}

// OwnerAccessByID implements oauth.Store.
func (s *Store) OwnerAccessByID(ctx context.Context, id uuid.UUID) (identity.OwnerAccess, error) {
	a, err := s.q(ctx).OwnerAccessByID(ctx, id)
	return toOwnerAccess(a), notFound(err)
}

// MoveOwnerAccess implements oauth.Store.
func (s *Store) MoveOwnerAccess(ctx context.Context, a identity.OwnerAccess, from identity.OwnerAccessState, after time.Time) error {
	rows, err := s.q(ctx).MoveOwnerAccess(ctx, gen.MoveOwnerAccessParams{
		ID: a.ID, State: string(a.State), Scopes: a.Scopes, ChannelIds: a.Channels, Reason: optionalText(a.Reason),
		DecidedAt: a.DecidedAt, Until: a.Until, FromState: string(from), After: after,
	})
	return one(rows, err, identity.ErrNotFound)
}

// OfferedOwnerAccess implements oauth.Store.
func (s *Store) OfferedOwnerAccess(ctx context.Context, keyID, messageID uuid.UUID, after time.Time) (identity.OwnerAccess, error) {
	a, err := s.q(ctx).OfferedOwnerAccess(ctx, gen.OfferedOwnerAccessParams{KeyID: keyID, MessageID: &messageID, CreatedAt: after})
	return toOwnerAccess(a), notFound(err)
}

// WaitingOwnerAccess implements oauth.Store.
func (s *Store) WaitingOwnerAccess(ctx context.Context, keyID uuid.UUID, after time.Time) (int, error) {
	n, err := s.q(ctx).WaitingOwnerAccess(ctx, gen.WaitingOwnerAccessParams{KeyID: keyID, CreatedAt: after})
	return int(n), err
}

// WaitingOwnerAccessOf implements oauth.Store.
func (s *Store) WaitingOwnerAccessOf(ctx context.Context, owner uuid.UUID, after time.Time) ([]identity.OwnerAccess, error) {
	rows, err := s.q(ctx).WaitingOwnerAccessOf(ctx, gen.WaitingOwnerAccessOfParams{OwnerID: owner, CreatedAt: after})
	return mapAll(rows, toOwnerAccess), err
}

// EndOwnerAccessOfKey implements identity.Store.
func (s *Store) EndOwnerAccessOfKey(ctx context.Context, keyID uuid.UUID, at time.Time) ([]uuid.UUID, error) {
	owners, err := s.q(ctx).EndOwnerAccessOfKey(ctx, gen.EndOwnerAccessOfKeyParams{KeyID: keyID, Until: &at})
	slices.SortFunc(owners, uuid.UUID.Compare)
	return slices.Compact(owners), err
}

// EndMentionAccess implements oauth.Store.
func (s *Store) EndMentionAccess(ctx context.Context, keys []uuid.UUID, channelID, owner uuid.UUID, at time.Time) error {
	_, err := s.q(ctx).EndMentionAccess(ctx, gen.EndMentionAccessParams{ChannelID: &channelID, OwnerID: owner, Until: &at, Keys: keys})
	return err
}

// EndAllOwnerAccess implements oauth.Store.
func (s *Store) EndAllOwnerAccess(ctx context.Context, at time.Time) error {
	return s.q(ctx).EndAllOwnerAccess(ctx, &at)
}

// GrantedOwnerAccess implements identity.Store.
func (s *Store) GrantedOwnerAccess(ctx context.Context, keyID, handle uuid.UUID, now time.Time) (identity.OwnerAccess, error) {
	a, err := s.q(ctx).GrantedOwnerAccess(ctx, gen.GrantedOwnerAccessParams{KeyID: keyID, ID: handle, Until: &now})
	return toOwnerAccess(a), notFound(err)
}

// StandingOwnerAccessOf implements identity.Store.
func (s *Store) StandingOwnerAccessOf(ctx context.Context, keyIDs []uuid.UUID, now time.Time) (map[uuid.UUID]time.Time, error) {
	rows, err := s.q(ctx).StandingOwnerAccessOf(ctx, gen.StandingOwnerAccessOfParams{Until: &now, Keys: keyIDs})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]time.Time, len(rows))
	for _, r := range rows {
		out[r.KeyID] = r.Until
	}
	return out, nil
}

// DeleteOverOwnerAccess implements oauth.Store.
func (s *Store) DeleteOverOwnerAccess(ctx context.Context, before time.Time) (int64, error) {
	return s.q(ctx).DeleteOverOwnerAccess(ctx, before)
}
