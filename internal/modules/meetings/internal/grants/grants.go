// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package grants keeps the module's OAuth grants at the meeting tools, a
// channel's feed and a person's connection alike: their tokens sealed
// under SECRETS_KEK bound to the row that holds them, and refreshed by
// rho-kit's Connector under that row's lock, a minute before they end and
// once they are RenewEvery old.
package grants

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
	"github.com/bds421/rho-kit/crypto/v2/envelope"
	xoauth2 "golang.org/x/oauth2"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// RefreshAhead is how long before its end an access token is refreshed
// (oauth2.WithConnectorRefreshAhead).
const RefreshAhead = time.Minute

// RenewEvery is how old a grant's tokens get before they are renewed
// unasked (oauth2.RenewalDue): Zoom lets a refresh token lapse after 90
// days unused, Google after six months.
const RenewEvery = 60 * 24 * time.Hour

// Kept is a grant as its row keeps it: the sealed tokens, when the access
// token ends and when they were issued.
type Kept struct {
	Sealed      []byte
	ExpiresAt   *time.Time
	RefreshedAt time.Time
}

// Row is where a grant is kept: a feed or a connection.
type Row interface {
	// Binding is what the tokens are sealed to.
	Binding() []string
	// Load reads the grant as stored.
	Load(ctx context.Context) (Kept, error)
	// Lock locks the row, calls renew with the grant as stored and
	// stores what renew returns (nil keeps it); it returns the grant as
	// stored afterwards.
	Lock(ctx context.Context, renew func(Kept) (*Kept, error)) (Kept, error)
}

// Keeper seals, opens and refreshes grants on the module's facade.
type Keeper struct{ s *meetings.Service }

// New returns the keeper on the facade's sealer, Connector and clock.
func New(s *meetings.Service) Keeper { return Keeper{s: s} }

// Seal seals t bound to binding, as issued now.
func (k Keeper) Seal(ctx context.Context, t meetings.Tokens, binding []string) (Kept, error) {
	plain, err := json.Marshal(t)
	if err != nil {
		return Kept{}, err
	}
	g := Kept{RefreshedAt: k.s.Now()}
	if g.Sealed, err = k.s.Tokens.Seal(ctx, plain, binding...); err != nil {
		return Kept{}, err
	}
	if !t.Expiry.IsZero() {
		g.ExpiresAt = &t.Expiry
	}
	return g, nil
}

// Open opens a grant's tokens.
func (k Keeper) Open(ctx context.Context, sealed []byte, binding []string) (meetings.Tokens, error) {
	plain, err := k.s.Tokens.Open(ctx, sealed, binding...)
	if unreadable(err) {
		return meetings.Tokens{}, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	if err != nil {
		return meetings.Tokens{}, err
	}
	var t meetings.Tokens
	if err := json.Unmarshal(plain, &t); err != nil {
		return meetings.Tokens{}, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	return t, nil
}

// ErrUnreadable: sealed tokens that never open, as they are not sealed
// with this key, for this binding or whole; trying again does not help.
// Any other failure of Open (the key service unreachable) may pass.
var ErrUnreadable = errors.New("grants: the sealed tokens do not open")

// unreadable tells whether a seal failed for good.
func unreadable(err error) bool {
	for _, e := range []error{envelope.ErrAuthFailed, envelope.ErrMalformed, envelope.ErrTruncated, envelope.ErrUnsupportedVer} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// Revocable is the token that ends the grant at the tool: the refresh
// token, else the access token; empty when the tokens do not open.
func (k Keeper) Revocable(ctx context.Context, sealed []byte, binding []string) string {
	t, err := k.Open(ctx, sealed, binding)
	if err != nil {
		return ""
	}
	if t.Refresh != "" {
		return t.Refresh
	}
	return t.Access
}

// Access is the row's access token at the authorization server p,
// refreshed by rho-kit's Connector under the row's lock when it ends
// within RefreshAhead or was issued RenewEvery ago. A refused refresh is
// meetings.ErrGrantRefused, any other failure meetings.ErrUnavailable.
func (k Keeper) Access(ctx context.Context, p oauth2.Provider, row Row) (string, error) {
	kept, err := row.Load(ctx)
	if err != nil {
		return "", err
	}
	current, err := k.Open(ctx, kept.Sealed, row.Binding())
	if err != nil {
		return "", err
	}
	t, err := k.s.OAuth.Fresh(ctx, p, Token(current), &store{k: k, row: row, kept: kept})
	switch {
	case errors.Is(err, oauth2.ErrGrantRefused):
		return "", meetings.ErrGrantRefused
	case errors.Is(err, oauth2.ErrTokenRefresh):
		return "", fmt.Errorf("%w: %w", meetings.ErrUnavailable, err)
	case err != nil:
		return "", err
	}
	return t.AccessToken, nil
}

// TokensOf are the tokens of an OAuth answer, as they are sealed, with
// the scope it granted (RFC 6749 5.1) when it says.
func TokensOf(t *xoauth2.Token) meetings.Tokens {
	scope, _ := t.Extra("scope").(string)
	return meetings.Tokens{Access: t.AccessToken, Refresh: t.RefreshToken, Expiry: t.Expiry, Scope: scope}
}

// Granted tells whether t's grant has scope.
func Granted(t meetings.Tokens, scope string) bool {
	return slices.Contains(strings.Fields(t.Scope), scope)
}

// Token is t as rho-kit's Connector refreshes it.
func Token(t meetings.Tokens) *xoauth2.Token {
	return &xoauth2.Token{AccessToken: t.Access, TokenType: "Bearer", RefreshToken: t.Refresh, Expiry: t.Expiry}
}

// store is a row's sealed tokens as rho-kit's Connector reads and
// refreshes them (oauth2.TokenStore, oauth2.RenewalDue).
type store struct {
	k    Keeper
	row  Row
	kept Kept
}

// Token implements oauth2.TokenStore.
func (s *store) Token(ctx context.Context) (*xoauth2.Token, error) {
	kept, err := s.row.Load(ctx)
	if err != nil {
		return nil, err
	}
	s.kept = kept
	t, err := s.k.Open(ctx, kept.Sealed, s.row.Binding())
	return Token(t), err
}

// UpdateToken implements oauth2.TokenStore.
func (s *store) UpdateToken(ctx context.Context, update func(*xoauth2.Token) (*xoauth2.Token, error)) (*xoauth2.Token, error) {
	stored, err := s.row.Lock(ctx, func(cur Kept) (*Kept, error) {
		s.kept = cur
		t, err := s.k.Open(ctx, cur.Sealed, s.row.Binding())
		if err != nil {
			return nil, err
		}
		fresh, err := update(Token(t))
		if err != nil || fresh == nil {
			return nil, err
		}
		tokens := TokensOf(fresh)
		// A refresh that names no scope keeps the grant's (RFC 6749 6).
		tokens.Scope = cmp.Or(tokens.Scope, t.Scope)
		next, err := s.k.Seal(ctx, tokens, s.row.Binding())
		return &next, err
	})
	if err != nil {
		return nil, err
	}
	s.kept = stored
	t, err := s.k.Open(ctx, stored.Sealed, s.row.Binding())
	return Token(t), err
}

// RenewalDue implements oauth2.RenewalDue: a tool lets a refresh token
// lapse unused, so tokens issued RenewEvery ago are renewed although the
// access token still holds.
func (s *store) RenewalDue(*xoauth2.Token) bool {
	return !s.k.s.Now().Before(s.kept.RefreshedAt.Add(RenewEvery))
}
