// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connectors

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
	xoauth2 "golang.org/x/oauth2"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// keeper opens a connection's tokens and keeps them fresh: the runtime's
// for remote servers in the work role, the service's for built-in
// connectors in the api, where their app's secret is.
type keeper struct {
	store  Store
	sealer tokenBox
	// tokens refreshes through rho-kit's Connector; the work role starts
	// no sign-in, so its states stay empty.
	tokens *oauth2.Connector
	now    func() time.Time
	// renewAfter is how old a grant gets before it is refreshed unasked,
	// so the provider does not let an unused one lapse; never when zero.
	renewAfter time.Duration
}

// renewDue tells whether c's tokens are renewAfter old.
func (k keeper) renewDue(c Connection) bool {
	last := c.ConnectedAt
	if c.RefreshedAt != nil {
		last = *c.RefreshedAt
	}
	return k.renewAfter > 0 && !k.now().Before(last.Add(k.renewAfter))
}

// remoteProvider is the authorization server a remote server's
// connection refreshes at: a public client, as it signed in.
func remoteProvider(c Connection) oauth2.Provider {
	return oauth2.Provider{Issuer: c.Issuer, TokenURL: c.TokenEndpoint, ClientID: c.ClientID, Resource: c.Resource}
}

// fresh opens conn's tokens and, through rho-kit's Connector, refreshes
// them at p when they end soon. The refresh holds the connection locked
// and refreshes only what is still stale, so of two runs at once one
// refreshes and the other uses its tokens: a rotating refresh token is
// never used twice, which an authorization server that detects reuse
// would answer by revoking them all. A refresh that failed after another
// stored new tokens uses those. A grant the server refuses (rho-kit's
// ErrGrantRefused, a 400 or 401) is ErrNotConnected, so the person
// connects again; a 408 or 429 is ErrTokenRefresh, unavailable for now.
func (k keeper) fresh(ctx context.Context, conn *Connection, p oauth2.Provider) (Tokens, error) {
	tokens, err := open(ctx, k.sealer, *conn)
	if err != nil || !k.tokens.Stale(tokens.oauth()) && !k.renewDue(*conn) {
		return tokens, err
	}
	g := &grant{k: k, conn: *conn}
	t, err := k.tokens.Fresh(ctx, p, tokens.oauth(), g)
	if errors.Is(err, oauth2.ErrGrantRefused) { // revoked or expired: only a new sign-in helps
		return Tokens{}, fmt.Errorf("%w: the server refused the connection's refresh, connect again", ErrNotConnected)
	}
	if err != nil {
		return Tokens{}, err
	}
	*conn = g.conn
	return tokensOf(t), nil
}

// grant is one connection's tokens as the Connector keeps them fresh
// (oauth2.TokenStore): sealed in the connection, and refreshed under its
// row lock (Store.RefreshConnection). conn is the connection as last read.
type grant struct {
	k    keeper
	conn Connection
}

// Token implements oauth2.TokenStore.
func (g *grant) Token(ctx context.Context) (*xoauth2.Token, error) {
	stored, err := g.k.store.Connection(ctx, g.conn.ID)
	if err != nil {
		return nil, err
	}
	t, err := open(ctx, g.k.sealer, stored)
	if err != nil {
		return nil, err
	}
	g.conn = stored
	return t.oauth(), nil
}

// RenewalDue implements oauth2.RenewalDue: a grant renewAfter old is
// refreshed though its access token still holds.
func (g *grant) RenewalDue(*xoauth2.Token) bool { return g.k.renewDue(g.conn) }

// UpdateToken implements oauth2.TokenStore.
func (g *grant) UpdateToken(ctx context.Context, update func(stored *xoauth2.Token) (*xoauth2.Token, error)) (*xoauth2.Token, error) {
	var out *xoauth2.Token
	stored, err := g.k.store.RefreshConnection(ctx, g.conn.ID, g.k.now(), func(cur Connection) (*Connection, error) {
		tokens, err := open(ctx, g.k.sealer, cur)
		if err != nil {
			return nil, err
		}
		next, err := update(tokens.oauth())
		if err != nil || next == nil {
			out = tokens.oauth()
			return nil, err
		}
		out = next
		renewed := tokensOf(next)
		// A refresh that names no refresh token keeps the one it used
		// (RFC 6749 6), as Google's do.
		if renewed.Refresh == "" {
			renewed.Refresh = tokens.Refresh
		}
		return sealed(ctx, g.k.sealer, cur, renewed)
	})
	if err != nil {
		return nil, err
	}
	g.conn = stored
	return out, nil
}

// sealed is cur with renewed sealed in place of its tokens.
func sealed(ctx context.Context, sealer tokenBox, cur Connection, renewed Tokens) (*Connection, error) {
	next := cur
	var err error
	if next.Sealed, err = seal(ctx, sealer, next, renewed); err != nil {
		return nil, err
	}
	if !renewed.Expiry.IsZero() {
		next.ExpiresAt = &renewed.Expiry
	}
	return &next, nil
}

// seal seals tokens bound to the connection's server, side and owner, the
// key it is stored under.
func seal(ctx context.Context, box tokenBox, c Connection, t Tokens) ([]byte, error) {
	plain, err := json.Marshal(t)
	if err != nil {
		return nil, err
	}
	return box.sealer.Seal(ctx, plain, box.bind(c)...)
}

// open opens a connection's tokens.
func open(ctx context.Context, box tokenBox, c Connection) (Tokens, error) {
	plain, err := box.sealer.Open(ctx, c.Sealed, box.bind(c)...)
	if err != nil {
		return Tokens{}, err
	}
	var t Tokens
	err = json.Unmarshal(plain, &t)
	return t, err
}

func binding(c Connection) []string {
	b := []string{"connector-connection", c.ServerID.String(), string(c.Side), c.OwnerID.String()}
	// A remote server's connection has no account; its binding stays as
	// it was, so the tokens sealed before accounts still open.
	if c.Account != "" {
		b = append(b, c.Account)
	}
	// An own app's tokens open only for its client.
	if c.App == AppOwn {
		b = append(b, string(AppOwn), c.ClientID)
	}
	return b
}

// remoteBinding is a remote server's connection's binding: binding and
// where the work role sends its tokens. The api writes connections and
// revocation jobs but cannot open their tokens (docs/explanation/assistants.md#who-pays); a token whose
// connection it pointed at another issuer, endpoint, client or resource
// no longer opens, so the work role never sends it there.
func remoteBinding(c Connection) []string {
	return append(binding(c), endpoints(c)...)
}

// endpoints are where the work role sends a remote connection's tokens.
func endpoints(c Connection) []string {
	return []string{"endpoints", c.Issuer, c.TokenEndpoint, c.RevocationEndpoint, c.ClientID, c.Resource}
}

// tokenBox seals and opens connections' tokens with their binding.
type tokenBox struct {
	sealer Sealer
	bind   func(Connection) []string
}

// remoteTokens is the box of a remote server's tokens.
func remoteTokens(s Sealer) tokenBox { return tokenBox{sealer: s, bind: remoteBinding} }

// builtinTokenBox is the box of a built-in connector's tokens, which the
// api, their only user, seals and opens.
func builtinTokenBox(s Sealer) tokenBox { return tokenBox{sealer: s, bind: binding} }

// renewBuiltinEvery is how old a built-in connector's grant gets before
// it is renewed unasked: Google lets a refresh token lapse after six
// months unused.
const renewBuiltinEvery = 60 * 24 * time.Hour

// RenewAccounts refreshes the grants of the people's connections to the
// built-in connector name that are renewBuiltinEvery old, so an account
// a person rarely uses stays connected. A grant the provider refuses is
// removed, so it is not tried again each round, and its person sees the
// account gone and connects it again. It checks no caller: the module
// that provides the connector runs it in its worker.
func (s *Service) RenewAccounts(ctx context.Context, name string) error {
	srv, err := s.builtinServer(ctx, name)
	if errors.Is(err, ErrNotFound) || err == nil && !srv.Enabled {
		return nil
	}
	if err != nil {
		return err
	}
	conns, err := s.store.ServerConnections(ctx, srv.ID)
	if err != nil {
		return err
	}
	var errs []error
	for _, c := range usable(srv, conns) {
		if !s.tokens.renewDue(c) {
			continue
		}
		_, err := s.AccessToken(ctx, c.ID)
		if errors.Is(err, ErrNotConnected) {
			err = s.refused(ctx, c)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("renew connection %s: %w", c.ID, err))
		}
	}
	return errors.Join(errs...)
}

// refused removes a person's connection whose grant the provider refused,
// told to them alone; there is nothing left to revoke.
func (s *Service) refused(ctx context.Context, c Connection) error {
	if err := s.store.DeleteConnection(ctx, c.ID, connectionEvent(c, []string{chat.UserTopic(c.OwnerID)})); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	s.record(ctx, audit.ConnectorDisconnected, "connector-connections/"+c.ID.String(), map[string]string{
		"server": c.ServerID.String(), "side": string(c.Side), "owner": ownerText(c.OwnerID), "reason": "refused",
	})
	return nil
}

// RemoteTokenBinding is the binding of a remote server's connection's
// tokens, which a revoke job carries through its JSON in full.
func RemoteTokenBinding(c Connection) []string { return remoteBinding(c) }
