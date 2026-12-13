// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package oauth

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/server/v2"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// protocol is the part as the kit's server.Store and server.Grants: the
// protocol's state lives in identity's tables, a grant is a key.
type protocol struct{ s *Service }

var (
	_ server.Store  = protocol{}
	_ server.Grants = protocol{}
)

func toKitClient(c identity.OAuthClient) server.Client {
	return server.Client{
		ID: c.ID, Name: c.Name, RedirectURIs: c.RedirectURIs, Source: server.ClientSource(c.Source), SecretHash: c.SecretHash,
		CreatedAt: c.CreatedAt, FetchedAt: c.FetchedAt,
	}
}

func fromKitClient(c server.Client) identity.OAuthClient {
	return identity.OAuthClient{
		ID: c.ID, Name: c.Name, RedirectURIs: c.RedirectURIs, Source: identity.OAuthSource(c.Source), SecretHash: c.SecretHash,
		CreatedAt: c.CreatedAt, FetchedAt: c.FetchedAt,
	}
}

// kitErr is err in the kit's terms: identity.ErrNotFound is
// server.ErrNotFound.
func kitErr(err error) error {
	if errors.Is(err, identity.ErrNotFound) {
		return server.ErrNotFound
	}
	return err
}

// Client implements server.Store; a deleted client is unknown.
func (p protocol) Client(ctx context.Context, id string) (server.Client, error) {
	c, err := p.s.store.OAuthClientByID(ctx, id)
	if err != nil {
		return server.Client{}, kitErr(err)
	}
	if c.DeletedAt != nil {
		return server.Client{}, server.ErrNotFound
	}
	return toKitClient(c), nil
}

// SaveClient implements server.Store.
func (p protocol) SaveClient(ctx context.Context, c server.Client) error {
	return p.s.store.SaveOAuthClient(ctx, fromKitClient(c))
}

// SaveCode implements server.Store: the code goes on its request (Ref).
func (p protocol) SaveCode(ctx context.Context, c server.Code) error {
	return saveCode(ctx, p.s.store, c)
}

func saveCode(ctx context.Context, store Store, c server.Code) error {
	id, err := uuid.Parse(c.Ref)
	if err != nil {
		return fmt.Errorf("oauth: code of request %q: %w", c.Ref, err)
	}
	keyID, err := uuid.Parse(c.GrantID)
	if err != nil {
		return fmt.Errorf("oauth: code of grant %q: %w", c.GrantID, err)
	}
	return store.ApproveOAuthRequest(ctx, id, keyID, c.Hash, c.ExpiresAt, c.CreatedAt)
}

func toKitCode(r Request) server.Code {
	c := server.Code{
		Hash: r.CodeHash, ClientID: r.ClientID, RedirectURI: r.RedirectURI, CodeChallenge: r.CodeChallenge, Ref: r.ID.String(),
		CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, UsedAt: r.UsedAt,
	}
	if r.KeyID != nil {
		c.GrantID = r.KeyID.String()
	}
	return c
}

// Code implements server.Store.
func (p protocol) Code(ctx context.Context, hash []byte) (server.Code, error) {
	r, err := p.s.store.OAuthRequestByCode(ctx, hash)
	if err != nil {
		return server.Code{}, kitErr(err)
	}
	return toKitCode(r), nil
}

// Redeem implements server.Store: the code is marked used and the access
// token and refresh family kept in one transaction, so a code redeems
// once.
func (p protocol) Redeem(ctx context.Context, hash []byte, at time.Time, access server.Token, family server.Family) error {
	return identity.InTxAs(ctx, p.s.kernel, func(ctx context.Context, tx Store) error {
		r, err := tx.OAuthRequestByCode(ctx, hash)
		switch {
		case err != nil:
			return kitErr(err)
		case r.UsedAt != nil:
			return server.ErrUsed
		}
		if err := tx.UseOAuthRequest(ctx, r.ID, at); err != nil {
			if errors.Is(err, identity.ErrNotFound) {
				return server.ErrUsed
			}
			return err
		}
		keyID, err := grantKey(family.GrantID)
		if err != nil {
			return err
		}
		if err := tx.InsertOAuthRefreshFamily(ctx, identity.OAuthRefreshFamily{
			Hash: family.Hash, KeyID: keyID, ClientID: family.ClientID, CreatedAt: family.CreatedAt, ExpiresAt: family.ExpiresAt,
			CurrentHash: family.CurrentHash,
		}); err != nil {
			return err
		}
		return insertAccess(ctx, tx, access)
	})
}

func grantKey(grantID string) (uuid.UUID, error) {
	keyID, err := uuid.Parse(grantID)
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("oauth: token of grant %q: %w", grantID, err)
	}
	return keyID, nil
}

func insertAccess(ctx context.Context, tx Store, t server.Token) error {
	keyID, err := grantKey(t.GrantID)
	if err != nil {
		return err
	}
	return tx.InsertOAuthToken(ctx, identity.OAuthToken{
		Hash: t.Hash, KeyID: keyID, ClientID: t.ClientID, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt,
	})
}

// Token implements server.Store: access tokens only; a refresh token is a
// family's.
func (p protocol) Token(ctx context.Context, hash []byte) (server.Token, error) {
	t, err := p.s.store.OAuthTokenByHash(ctx, hash)
	if err != nil {
		return server.Token{}, kitErr(err)
	}
	return server.Token{Hash: t.Hash, GrantID: t.KeyID.String(), ClientID: t.ClientID, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt}, nil
}

// Family implements server.Store.
func (p protocol) Family(ctx context.Context, hash []byte) (server.Family, error) {
	f, err := p.s.store.OAuthRefreshFamilyByHash(ctx, hash)
	if err != nil {
		return server.Family{}, kitErr(err)
	}
	return server.Family{
		Hash: f.Hash, GrantID: f.KeyID.String(), ClientID: f.ClientID, CreatedAt: f.CreatedAt, ExpiresAt: f.ExpiresAt,
		CurrentHash: f.CurrentHash, PreviousHash: f.PreviousHash, PreviousUsedAt: f.PreviousUsedAt, Successor: f.Successor,
	}, nil
}

// RotateFamily implements server.Store: compare-and-set on the family's
// current token, with the new access token in the same transaction.
func (p protocol) RotateFamily(ctx context.Context, hash, current []byte, at time.Time, next, successor []byte, access server.Token) error {
	return identity.InTxAs(ctx, p.s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.RotateOAuthRefreshFamily(ctx, hash, current, at, next, successor); err != nil {
			if !errors.Is(err, identity.ErrNotFound) {
				return err
			}
			if _, err := tx.OAuthRefreshFamilyByHash(ctx, hash); err != nil {
				return kitErr(err)
			}
			return server.ErrUsed
		}
		return insertAccess(ctx, tx, access)
	})
}

// ClearPrevious implements server.Store: the sealed answer is kept only
// for the retry minute.
func (p protocol) ClearPrevious(ctx context.Context, before time.Time) error {
	_, err := p.s.store.ClearOAuthRefreshPrevious(ctx, before)
	return err
}

// DeleteGrantTokens implements server.Store.
func (p protocol) DeleteGrantTokens(ctx context.Context, grantID string) error {
	keyID, err := uuid.Parse(grantID)
	if err != nil {
		return nil //nolint:nilerr // no grant of this part has such an id, so it has no tokens
	}
	return p.s.store.DeleteOAuthTokensOfKey(ctx, keyID)
}

// DeleteExpired implements server.Store. A grant whose refresh family ran
// out with it is recorded as ended by expiry, once. What lets a tool no
// longer read for its owner goes OwnerAccessKept later, with the tool's
// reason.
func (p protocol) DeleteExpired(ctx context.Context, now time.Time) error {
	if _, err := p.s.store.DeleteOverOwnerAccess(ctx, now.Add(-OwnerAccessKept)); err != nil {
		return fmt.Errorf("delete owner access over: %w", err)
	}
	if _, err := p.s.store.DeleteExpiredOAuthRequests(ctx, now); err != nil {
		return fmt.Errorf("delete expired requests: %w", err)
	}
	keys, err := p.s.store.DeleteExpiredOAuthRefreshFamilies(ctx, now)
	if err != nil {
		return fmt.Errorf("delete expired refresh families: %w", err)
	}
	if _, err := p.s.store.DeleteExpiredOAuthTokens(ctx, now); err != nil {
		return fmt.Errorf("delete expired tokens: %w", err)
	}
	ended := map[uuid.UUID]bool{}
	for _, keyID := range keys {
		if ended[keyID] {
			continue
		}
		key, err := p.s.store.APIKeyByID(ctx, keyID)
		if err != nil || key.Revoked || now.Before(key.ExpiresAt) {
			continue // a grant ended otherwise
		}
		ended[keyID] = true
		p.s.kernel.Audit(ctx, audit.Entry{
			Action: audit.OAuthGrantEnded, Actor: key.UserID, KeyID: key.ID, Target: identity.KeyTarget(key.ID),
			Outcome: audit.OutcomeSuccess, Details: grantDetails(key, "expiry"),
		})
	}
	return nil
}

// DeleteUnclaimedClients implements server.Store.
func (p protocol) DeleteUnclaimedClients(ctx context.Context, before time.Time) (int, error) {
	n, err := p.s.store.DeleteUnclaimedOAuthClients(ctx, before)
	return int(n), err
}

// Live implements server.Grants: a grant holds while its key is live and
// its service account enabled.
func (p protocol) Live(ctx context.Context, id, clientID string, now time.Time) (server.Grant, error) {
	keyID, err := uuid.Parse(id)
	if err != nil {
		return server.Grant{}, server.ErrGrantEnded
	}
	key, err := p.s.store.APIKeyByID(ctx, keyID)
	switch {
	case errors.Is(err, identity.ErrNotFound):
		return server.Grant{}, server.ErrGrantEnded
	case err != nil:
		return server.Grant{}, err
	case key.ClientID == nil || *key.ClientID != clientID || key.Revoked || expired(key.ExpiresAt, now):
		return server.Grant{}, server.ErrGrantEnded
	}
	account, err := p.s.store.UserByID(ctx, key.UserID)
	if err != nil {
		return server.Grant{}, kitErrGrant(err)
	}
	if account.Disabled || account.OwnerID == nil {
		return server.Grant{}, server.ErrGrantEnded
	}
	return server.Grant{ID: id, Scopes: key.Scopes, ExpiresAt: key.ExpiresAt}, nil
}

func kitErrGrant(err error) error {
	if errors.Is(err, identity.ErrNotFound) {
		return server.ErrGrantEnded
	}
	return err
}

// End implements server.Grants.
func (p protocol) End(ctx context.Context, id string, reason server.EndReason) error {
	keyID, err := uuid.Parse(id)
	if err != nil {
		return nil //nolint:nilerr // no grant of this part has such an id
	}
	p.s.end(ctx, keyID, string(reason))
	return nil
}

// gate is the workspace's mcpOAuth (identity.Workspace.AllowsClient),
// checked whenever a client starts or continues a flow.
func (s *Service) gate(ctx context.Context, c server.Client) error {
	w, err := s.store.Workspace(ctx)
	if err != nil {
		return fmt.Errorf("read the workspace: %w", err)
	}
	if !w.AllowsClient(fromKitClient(c)) {
		return fmt.Errorf("%w: the workspace does not let this client sign in", server.ErrClosed)
	}
	return nil
}

// event counts registrations for the metric and its alert.
func (s *Service) event(e server.Event) {
	if e.Kind == "registered" {
		s.registered()
	}
}

// Registering bounds Dynamic Client Registration before the kit's
// registration handler runs: per client prefix and from every address.
func (s *Service) Registering(ctx context.Context) error {
	if err := identity.Allow(ctx, s.registrationsPerPrefix, "prefix:"+identity.ClientKey(ctx)); err != nil {
		return err
	}
	return identity.Allow(ctx, s.registrationsInAll, "all")
}

// end ends a grant for a reason (details.by) that no person gave: its
// tokens and what it may read for its owner go, and it is recorded. A
// grant that ended before is left.
func (s *Service) end(ctx context.Context, keyID uuid.UUID, by string) {
	now := s.kernel.Now()
	var key identity.APIKey
	err := identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		var err error
		if key, err = tx.RevokeGrant(ctx, keyID, now); err != nil {
			return err
		}
		return endedWith(ctx, tx, key, now)
	})
	if err != nil {
		return // ended before, or the next call ends it: the tokens of a revoked grant do not work
	}
	s.kernel.Audit(ctx, audit.Entry{
		Action: audit.OAuthGrantEnded, Actor: key.UserID, KeyID: keyID, Target: identity.KeyTarget(keyID), Outcome: audit.OutcomeSuccess,
		Details: grantDetails(key, by),
	})
	s.kernel.KeyRevoked(ctx, key.UserID)
}

// endedWith is what goes with a revoked grant, in its transaction.
func endedWith(ctx context.Context, tx Store, key identity.APIKey, now time.Time) error {
	if err := tx.DeleteOAuthTokensOfKey(ctx, key.ID); err != nil {
		return err
	}
	if err := tx.EndOwnerAccessOfKey(ctx, key.ID, now); err != nil {
		return err
	}
	return tx.Emit(ctx, identity.APIKeysEvent(key.UserID))
}

// grantDetails are an ended grant's audit details: never the client's
// name, which the client chose.
func grantDetails(key identity.APIKey, by string) map[string]string {
	details := map[string]string{"owner": key.UserID.String(), "by": by}
	if key.ClientID != nil {
		details["client"] = *key.ClientID
	}
	return details
}

// Sweep deletes what no longer works: requests, codes and tokens over,
// and clients not registered in advance that nobody granted within a day.
func (s *Service) Sweep(ctx context.Context) (int, error) { return s.server.Sweep(ctx) }
