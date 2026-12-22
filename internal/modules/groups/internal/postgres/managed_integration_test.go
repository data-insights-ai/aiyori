// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"net/url"
	"slices"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/provisioning"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/groupstest"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Two PATCHes of a managed group at once: the second waits from its read
// on until the first wrote, so both members are in. The race is forced:
// the second starts while the first works out its change; were the group
// read without its lock, AwaitLockWait would fail.
func TestTwoChangesOfAManagedGroupAtOnceBothHold(t *testing.T) {
	pool, _ := testdb.New(t)
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	provider, ada, bob := signOnProvider(t, pool), account(t, pool), account(t, pool)
	conn := identity.ProvisioningAccount{AccountID: account(t, pool), ProviderID: provider}
	people := &groupstest.People{}
	people.Enable(ada, bob)
	service := groups.NewService(groups.Ports{Store: s, People: people, Providers: everyAccount{}, Now: func() time.Time {
		return time.Now().UTC().Truncate(time.Microsecond)
	}})
	g, err := service.CreateManaged(t.Context(), conn, groups.Managed{ExternalID: "g", DisplayName: "Ops"})
	if err != nil {
		t.Fatal(err)
	}
	add := func(id uuid.UUID, meanwhile func()) error {
		_, err := service.ChangeManaged(t.Context(), conn, g.ID, func(m groups.Managed) (groups.Managed, error) {
			meanwhile()
			m.Members = append(m.Members, id)
			return m, nil
		})
		return err
	}
	second := make(chan error, 1)
	err = add(ada, func() {
		go func() { second <- add(bob, func() {}) }()
		testdb.AwaitLockWait(t, pool, 1)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	got, err := service.ManagedGroup(t.Context(), conn, g.ID)
	if err != nil || len(got.Members) != 2 {
		t.Errorf("members %v, %v; want both", got.Members, err)
	}
}

// A provider deletes a member of a group while a change of the group adds
// an admin. The race is forced: the removal, which holds the admins, waits
// on the group; the change then adds the admin, whose row the new
// membership references. Did the removal lock the admins against that
// too, each would wait on the other, and PostgreSQL would end one.
func TestARemovalBesideAChangeThatAddsAnAdminBothHold(t *testing.T) {
	pool, _ := testdb.New(t)
	service, scim, asConn, conn, admin := provisioned(t, pool)
	leaver, err := scim.CreateUser(asConn, provisioning.Account{ExternalID: "00u1", Email: "leaver@example.org", DisplayName: "Leaver", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	g, err := service.CreateManaged(asConn, conn, groups.Managed{ExternalID: "g", DisplayName: "Ops", Members: []uuid.UUID{leaver.User.ID}})
	if err != nil {
		t.Fatal(err)
	}
	removed := make(chan error, 1)
	_, err = service.ChangeManaged(asConn, conn, g.ID, func(m groups.Managed) (groups.Managed, error) {
		go func() { removed <- scim.RemoveUser(asConn, leaver.User.ID) }()
		testdb.AwaitLockWait(t, pool, 1)
		m.Members = append(m.Members, admin)
		return m, nil
	})
	if err != nil {
		t.Errorf("the group's change: %v", err)
	}
	if err := <-removed; err != nil {
		t.Errorf("the removal: %v", err)
	}
	got, err := service.ManagedGroup(asConn, conn, g.ID)
	if err != nil || !slices.Equal(got.Members, []uuid.UUID{admin}) {
		t.Errorf("members %v, %v; want only the admin", got.Members, err)
	}
}

// provisioned is the groups service beside identity's provisioning on one
// database, with a provider's connection acting, and an admin.
func provisioned(t *testing.T, pool *pgxbackend.Pool) (*groups.Service, *provisioning.Service, context.Context, identity.ProvisioningAccount, uuid.UUID) {
	t.Helper()
	provider, admin := signOnProvider(t, pool), account(t, pool)
	if _, err := pool.Pool().Exec(t.Context(), "UPDATE identity.users SET role = 'admin' WHERE id = $1", admin); err != nil {
		t.Fatal(err)
	}
	store := testdb.IdentityStore(pool, false)
	core, err := identity.NewService(store, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		identity.Settings{PublicURL: &url.URL{Scheme: "https", Host: "chat.example"}, Scopes: identitytest.Scopes, Limits: identitytest.Limits})
	if err != nil {
		t.Fatal(err)
	}
	scim := provisioning.New(core, store)
	service := groups.NewService(groups.Ports{Store: postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {})),
		People: &groupstest.People{}, Providers: everyAccount{}, Now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }})
	scim.SetGroups(service)
	asAdmin := identity.WithPrincipal(t.Context(), identity.Principal{UserID: admin, Role: identity.RoleAdmin, SessionID: uuid.New(), SignedInAt: time.Now()})
	if _, err := scim.Connect(asAdmin, provider); err != nil {
		t.Fatal(err)
	}
	connections, err := scim.Connections(asAdmin)
	if err != nil || len(connections) != 1 {
		t.Fatalf("connections %+v, %v", connections, err)
	}
	conn := identity.ProvisioningAccount{AccountID: connections[0].AccountID, ProviderID: provider}
	asConn := identity.WithPrincipal(t.Context(), identity.Principal{UserID: conn.AccountID, Role: identity.RoleMember, KeyID: uuid.New(),
		Scopes: []string{identity.ScopeScimRead, identity.ScopeScimWrite}})
	return service, scim, asConn, conn, admin
}

// everyAccount is a provider that manages every account.
type everyAccount struct{}

func (everyAccount) ProviderNames(context.Context) (map[uuid.UUID]string, error) { return nil, nil }

func (everyAccount) ManagedOf(_ context.Context, _ uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return ids, nil
}
