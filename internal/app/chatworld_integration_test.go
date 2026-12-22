// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/outbox"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	chatpostgres "github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	identitypostgres "github.com/data-insights-ai/aiyori/internal/identity/postgres"
)

// chatWorld is chat and identity on a real database, as the app login,
// With Ada and Bob.
type chatWorld struct {
	t        *testing.T
	pool     *pgxbackend.Pool
	chats    *chat.Service
	rooms    *channels.Service
	posts    *messages.Service
	ids      *identity.Service
	store    *chatpostgres.Store
	ada, bob context.Context
}

func newChatWorld(t *testing.T) *chatWorld {
	t.Helper()
	pool, _ := testdb.New(t)
	return chatWorldOn(t, pool)
}

// chatWorldOn is a chatWorld on pool.
func chatWorldOn(t *testing.T, pool *pgxbackend.Pool) *chatWorld {
	t.Helper()
	ids, err := identity.NewService(identitypostgres.NewStore(pool), identitytest.NewCeremonies(), &identitytest.Authenticator{},
		adminSettings(cores.UploadLimits))
	if err != nil {
		t.Fatal(err)
	}
	store := chatpostgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	chats := chat.NewService(store, ids, membackend.New())
	w := &chatWorld{t: t, pool: pool, ids: ids, chats: chats, store: store, rooms: channels.New(chats, store), posts: messages.New(chats, store)}
	w.ada, w.bob = w.person("Ada"), w.person("Bob")
	return w
}

// person is a new member named name, as whom the returned context acts.
func (w *chatWorld) person(name string) context.Context { return w.account(name, identity.RoleMember) }

// account is a new person named name with role, as whom the returned
// context acts.
func (w *chatWorld) account(name string, role identity.Role) context.Context {
	w.t.Helper()
	u := identity.User{ID: uuid.NewV7(), Kind: identity.KindPerson, DisplayName: name, Email: strings.ToLower(name) + "@example.org", Role: role,
		Handle: slices.Repeat([]byte(uuid.NewV7().String()[:16]), 2), CreatedAt: time.Now()}
	store := identitypostgres.NewStore(w.pool)
	if err := store.InsertUser(w.t.Context(), u); err != nil {
		w.t.Fatal(err)
	}
	// A guest signs in only before its end (docs/explanation/guests.md).
	if role == identity.RoleGuest {
		if err := store.AdmitGuest(w.t.Context(), identity.Guest{UserID: u.ID, ExpiresAt: time.Now().Add(24 * time.Hour), CreatedAt: time.Now()}); err != nil {
			w.t.Fatal(err)
		}
	}
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: u.ID, Role: role})
}

// channel is a channel of kind Ada creates, with members added.
func (w *chatWorld) channel(kind chat.Kind, name string, members ...uuid.UUID) uuid.UUID {
	w.t.Helper()
	c, err := w.rooms.CreateChannel(w.ada, channels.NewChannel{Name: name, Kind: kind})
	if err != nil {
		w.t.Fatal(err)
	}
	for _, m := range members {
		if _, err := w.rooms.AddMember(w.ada, c.ID, m); err != nil {
			w.t.Fatal(err)
		}
	}
	return c.ID
}

// adminSettings are identity's settings for a workspace at chat.example
// whose keys may hold the admin scopes, with limits.
func adminSettings(limits identity.Limits) identity.Settings {
	return identity.Settings{
		PublicURL: &url.URL{Scheme: "https", Host: "chat.example"},
		Scopes:    []string{identity.ScopeIdentityAdminRead, identity.ScopeIdentityAdminWrite}, Limits: limits,
	}
}
