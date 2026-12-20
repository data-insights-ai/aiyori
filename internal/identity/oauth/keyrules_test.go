// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package oauth_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
	"github.com/data-insights-ai/aiyori/internal/identity/oauth"
)

// credential is an API key or a grant, issued with a channel limit and an
// end, as ADR 0009 and docs/explanation/mcp-oauth.md have them.
type credential struct {
	name string
	// issue answers the token, the key's id and the account it acts as.
	issue        func(t *testing.T, w world, channels []uuid.UUID, end time.Time) (token string, keyID, account uuid.UUID)
	authenticate func(w world, token string) (identity.Principal, error)
	revoke       func(t *testing.T, w world, token string, keyID uuid.UUID)
}

// open is a channel everyone reads, the service account a consent
// creates too.
type open struct{ identitytest.Readable }

func (open) CanRead(context.Context, uuid.UUID, uuid.UUID) (bool, error) { return true, nil }

var credentials = []credential{
	{
		name: "API key",
		issue: func(t *testing.T, w world, channels []uuid.UUID, end time.Time) (string, uuid.UUID, uuid.UUID) {
			t.Helper()
			issued, err := keys.New(w.h.Service, w.h.Store).CreateMyAPIKey(w.h.As(w.person.Token), identity.NewAPIKey{
				Name: "k", Scopes: []string{identity.ScopeIdentityRead}, Channels: channels, ExpiresAt: &end,
			})
			if err != nil {
				t.Fatal(err)
			}
			return issued.Token, issued.Key.ID, w.person.User.ID
		},
		authenticate: func(w world, token string) (identity.Principal, error) {
			return w.h.Service.AuthenticateKey(context.Background(), token)
		},
		revoke: func(t *testing.T, w world, _ string, keyID uuid.UUID) {
			t.Helper()
			if err := keys.New(w.h.Service, w.h.Store).RevokeMyAPIKey(w.h.As(w.person.Token), keyID); err != nil {
				t.Fatal(err)
			}
		},
	},
	{
		name: "grant",
		issue: func(t *testing.T, w world, channels []uuid.UUID, end time.Time) (string, uuid.UUID, uuid.UUID) {
			t.Helper()
			code := w.code(t, w.authorize(t, ""), oauth.Approval{Scopes: []string{identity.ScopeIdentityRead}, Channels: channels, ExpiresAt: &end})
			tokens, err := w.exchange(code)
			if err != nil {
				t.Fatal(err)
			}
			p, err := w.h.Service.AuthenticateGrant(context.Background(), tokens.AccessToken, "")
			if err != nil {
				t.Fatal(err)
			}
			return tokens.AccessToken, p.KeyID, p.UserID
		},
		authenticate: func(w world, token string) (identity.Principal, error) {
			return w.h.Service.AuthenticateGrant(context.Background(), token, "")
		},
		revoke: func(t *testing.T, w world, token string, _ uuid.UUID) {
			t.Helper()
			if err := w.s.Server().Revoke(context.Background(), token, w.client.Client.ID, ""); err != nil {
				t.Fatal(err)
			}
		},
	},
}

// ADR 0009's rules of a key hold for a connected tool's grant alike
// (docs/explanation/mcp-oauth.md): it is narrowed to its scopes and channels,
// a revocation holds on
// the next call, and it ends at its end and with its account.
func TestTheKeyRulesHoldForKeysAndGrants(t *testing.T) {
	for _, c := range credentials {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t, identity.WithChannels(open{}))
			channel := uuid.New()
			token, _, _ := c.issue(t, w, []uuid.UUID{channel}, w.h.Now.Add(48*time.Hour))
			p, err := c.authenticate(w, token)
			if err != nil {
				t.Fatal(err)
			}
			if !p.ViaKey() || !p.Limited() || !p.Allows(identity.ScopeIdentityRead) || p.Allows(identity.ScopeIdentityWrite) {
				t.Errorf("principal %+v, want narrowed to identity:read and one channel", p)
			}

			token, keyID, _ := c.issue(t, w, nil, w.h.Now.Add(48*time.Hour))
			c.revoke(t, w, token, keyID)
			if _, err := c.authenticate(w, token); !errors.Is(err, identity.ErrUnauthenticated) {
				t.Errorf("after revoking: %v, want ErrUnauthenticated", err)
			}

			token, _, _ = c.issue(t, w, nil, w.h.Now.Add(2*time.Hour))
			w.h.Advance(2 * time.Hour)
			if _, err := c.authenticate(w, token); !errors.Is(err, identity.ErrUnauthenticated) {
				t.Errorf("after its end: %v, want ErrUnauthenticated", err)
			}
		})
		t.Run(c.name+" ends with its account", func(t *testing.T) {
			w := newWorld(t)
			token, _, account := c.issue(t, w, nil, w.h.Now.Add(48*time.Hour))
			if _, err := w.h.Accounts.DisableUser(w.h.As(w.h.Admin().Token), account); err != nil {
				t.Fatal(err)
			}
			if _, err := c.authenticate(w, token); !errors.Is(err, identity.ErrUnauthenticated) {
				t.Errorf("after disabling its account: %v, want ErrUnauthenticated", err)
			}
		})
	}
}
