// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity/provisioning"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

type provisioningFixture struct {
	pool    *pgxbackend.Pool
	store   *postgres.Store
	service *identity.Service
	scim    *provisioning.Service
	asAda   context.Context
	asConn  context.Context
}

// newProvisioningFixture is Ada, an admin, and a provider whose
// provisioning she connected, on the real schema.
func newProvisioningFixture(t *testing.T) (*provisioningFixture, signon.SignOnProvider) {
	t.Helper()
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, postgres.WithOutbox(outbox.NewWriter(outbox.Table(pool), func() {})))
	service, err := identity.NewService(store, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		settingsWith(identitytest.Scopes...))
	if err != nil {
		t.Fatal(err)
	}
	invite, err := invitations.New(service, store).Bootstrap(context.Background(), "ada@example.org", identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	ada, _ := register(t, accounts.New(service, store), invite.Link, "Ada")
	f := &provisioningFixture{pool: pool, store: store, service: service, scim: provisioning.New(service, store), asAda: principal(t, service, ada.Token)}
	p := exampleProvider()
	if err := store.InsertSignOnProvider(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	c, err := f.scim.Connect(f.asAda, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	key, err := service.AuthenticateKey(context.Background(), c.Token)
	if err != nil {
		t.Fatal(err)
	}
	f.asConn = identity.WithPrincipal(context.Background(), key)
	return f, p
}

// A deactivation by the provider and an admin's disabling of the other
// admin at once leave one admin: the provider's step waits on the
// admins, which the disabling holds, and then sees it.
func TestADeactivationRacingTheOtherAdminsDisablingKeepsAnAdmin(t *testing.T) {
	f, _ := newProvisioningFixture(t)
	ctx := context.Background()
	invite, err := invitations.New(f.service, f.store).Bootstrap(ctx, "bob@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	bob, _ := register(t, accounts.New(f.service, f.store), invite.Link, "Bob")
	connections, _ := f.scim.Connections(f.asAda)
	if _, err := f.scim.Adopt(f.asAda, connections[0].ProviderID, bob.User.ID, "00u-bob"); err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.New(f.service, f.store).SetRole(f.asAda, bob.User.ID, identity.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	ada, err := identity.PrincipalFrom(f.asAda)
	if err != nil {
		t.Fatal(err)
	}
	disabling := hold(t, f.pool)
	_, err = disabling.Exec(ctx, "SELECT id FROM identity.users WHERE role = 'admin' AND kind = 'person' AND disabled_at IS NULL ORDER BY id FOR UPDATE")
	if err != nil {
		t.Fatal(err)
	}
	var done sync.WaitGroup
	var deactivated error
	done.Go(func() {
		_, deactivated = f.scim.UpdateUser(racing(t, f.asConn), bob.User.ID, provisioning.Account{ExternalID: "00u-bob", Email: "bob@example.org", Active: false})
	})
	testdb.AwaitLockWait(t, f.pool, 1)
	if _, err := disabling.Exec(ctx, "UPDATE identity.users SET disabled_at = now() WHERE id = $1", ada.UserID); err != nil {
		t.Fatal(err)
	}
	if err := disabling.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	done.Wait()
	if !errors.Is(deactivated, identity.ErrInvalidInput) {
		t.Fatalf("the last admin was deactivated: %v", deactivated)
	}
}

// A provider's change of an account waits on the account's lock
// (waysin.Of), which a registration through an invitation and a
// sign-on claiming the account hold while they add a way in. The change
// here writes only the links and the mark, no row a registration writes,
// so it waits only because held takes the account lock: without it,
// AwaitLockWait fails. Once the registration commits, the change finds
// the account as it left it and relinks it.
func TestAProvidersChangeWaitsOnTheAccountsLock(t *testing.T) {
	f, p := newProvisioningFixture(t)
	ctx := context.Background()
	carol, err := f.scim.CreateUser(f.asConn, provisioning.Account{ExternalID: "00u-carol", Email: "carol@example.org", DisplayName: "Carol", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	registering := hold(t, f.pool)
	if _, err := registering.Exec(ctx, "SELECT id FROM identity.users WHERE id = $1 FOR NO KEY UPDATE", carol.User.ID); err != nil {
		t.Fatal(err)
	}
	var done sync.WaitGroup
	var changed error
	done.Go(func() {
		_, changed = f.scim.UpdateUser(racing(t, f.asConn), carol.User.ID,
			provisioning.Account{ExternalID: "00u-carol-2", Email: "carol@example.org", DisplayName: "Carol", Active: true})
	})
	testdb.AwaitLockWait(t, f.pool, 1)
	if err := registering.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	done.Wait()
	if changed != nil {
		t.Fatal(changed)
	}
	if link, err := f.store.SignOnLinkBySubject(ctx, p.ID, "00u-carol-2"); err != nil || link.UserID != carol.User.ID {
		t.Fatalf("the new link: %+v, %v", link, err)
	}
}

// Two PATCHes of one person at once: the second waits from its read on
// until the first wrote, so a new name does not undo a deactivation. The
// race is forced: the second starts while the first works out its change;
// were the account read without its lock, AwaitLockWait would fail.
func TestTwoChangesOfAPersonAtOnceBothHold(t *testing.T) {
	f, _ := newProvisioningFixture(t)
	carol, err := f.scim.CreateUser(f.asConn, provisioning.Account{ExternalID: "00u-carol", Email: "carol@example.org", DisplayName: "Carol", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	change := func(edit func(*provisioning.Account)) error {
		_, err := f.scim.ChangeUser(racing(t, f.asConn), carol.User.ID, func(p provisioning.Provisioned) (provisioning.Account, error) {
			a := provisioning.Account{ExternalID: p.Managed.ExternalID, Email: p.User.Email, DisplayName: p.User.DisplayName, Active: p.Active()}
			edit(&a)
			return a, nil
		})
		return err
	}
	renamed := make(chan error, 1)
	err = change(func(a *provisioning.Account) {
		go func() { renamed <- change(func(a *provisioning.Account) { a.DisplayName = "Caroline" }) }()
		testdb.AwaitLockWait(t, f.pool, 1)
		a.Active = false
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-renamed; err != nil {
		t.Fatal(err)
	}
	got, err := f.scim.User(f.asConn, carol.User.ID)
	if err != nil || got.Active() || got.User.DisplayName != "Caroline" {
		t.Errorf("after both: %+v, %v; want Caroline, deactivated", got.User, err)
	}
}
