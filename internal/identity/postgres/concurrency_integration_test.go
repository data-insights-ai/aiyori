// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// inviteAll sends one invitation per caller for email at the same time
// and returns the outcomes in the callers' order.
func inviteAll(invites *invitations.Service, email string, callers []context.Context) ([]invitations.IssuedInvite, []error) {
	issued, errs := make([]invitations.IssuedInvite, len(callers)), make([]error, len(callers))
	var start, done sync.WaitGroup
	start.Add(1)
	for i, caller := range callers {
		done.Go(func() {
			start.Wait()
			issued[i], errs[i] = invites.Invite(caller, email, identity.RoleMember)
		})
	}
	start.Done()
	done.Wait()
	return issued, errs
}

// Concurrent invitations for one address: the database keeps one pending,
// and a member's never revokes an admin's.
func TestConcurrentInvitationsLeaveOnePending(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, postgres.WithOutbox(outbox.NewWriter(outbox.Table(pool), func() {})))
	service, err := identity.NewService(store, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		settingsWith(identity.ScopeIdentityAdminRead, identity.ScopeIdentityAdminWrite),
		identity.WithClock(func() time.Time { return time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC) }))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	adaInvite, _ := invitations.New(service, store).Bootstrap(ctx, "ada@example.org", identity.RoleAdmin)
	ada, _ := register(t, accounts.New(service, store), adaInvite.Link, "Ada")
	bobInvite, _ := invitations.New(service, store).Bootstrap(ctx, "bob@example.org", identity.RoleMember)
	bob, _ := register(t, accounts.New(service, store), bobInvite.Link, "Bob")
	as := func(u identity.User) context.Context {
		return identity.WithPrincipal(ctx, identity.Principal{UserID: u.ID, Role: u.Role, SessionID: uuid.New(), SignedInAt: time.Now()})
	}
	if _, err := settings.New(service, store).UpdateWorkspace(as(ada.User), settings.Change{Invitations: new(identity.WhoEveryone)}); err != nil {
		t.Fatal(err)
	}

	members := make([]context.Context, 8)
	for i := range members {
		members[i] = as(bob.User)
	}
	_, errs := inviteAll(invitations.New(service, store), "race@example.org", members)
	succeeded := 0
	for _, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case !errors.Is(err, identity.ErrInvalidInput):
			t.Errorf("a refused invitation: %v", err)
		}
	}
	if succeeded != 1 {
		t.Errorf("%d of the members' invitations went through, want 1", succeeded)
	}

	issued, errs := inviteAll(invitations.New(service, store), "duel@example.org", []context.Context{as(ada.User), as(bob.User)})
	if errs[0] == nil {
		stored, err := store.InviteByID(ctx, issued[0].Invite.ID)
		if err != nil || stored.RevokedAt != nil {
			t.Errorf("the admin's invitation: %+v, %v", stored, err)
		}
	}
	// An admin's may replace a member's that came first.
	if errs[0] == nil && errs[1] == nil {
		if stored, err := store.InviteByID(ctx, issued[1].Invite.ID); err != nil || stored.RevokedAt == nil {
			t.Errorf("the member's invitation stays pending beside the admin's: %+v, %v", stored, err)
		}
	}
}

// Two admins demoting each other at once leave one admin; two changes of
// different settings at once both hold.
func TestConcurrentAdminChangesKeepAnAdminAndEveryField(t *testing.T) {
	store, service, ada, grace := twoAdmins(t)
	ctx := context.Background()
	as := func(u identity.User) context.Context {
		return identity.WithPrincipal(ctx, identity.Principal{UserID: u.ID, Role: identity.RoleAdmin, SessionID: uuid.New(), SignedInAt: time.Now()})
	}

	var done sync.WaitGroup
	errs := make([]error, 2)
	done.Go(func() {
		_, errs[0] = accounts.New(service, store).SetRole(as(ada.User), grace.User.ID, identity.RoleMember)
	})
	done.Go(func() {
		_, errs[1] = accounts.New(service, store).SetRole(as(grace.User), ada.User.ID, identity.RoleMember)
	})
	done.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Errorf("both or neither demotion went through: %v", errs)
	}
	admins, err := store.LockAdmins(ctx)
	if err != nil || len(admins) != 1 {
		t.Errorf("admins after the demotions: %v, %v", admins, err)
	}

	admin := as(ada.User)
	if errs[0] != nil {
		admin = as(grace.User)
	}
	done.Go(func() {
		_, errs[0] = settings.New(service, store).UpdateWorkspace(admin, settings.Change{Name: new("Acme")})
	})
	done.Go(func() {
		_, errs[1] = settings.New(service, store).UpdateWorkspace(admin, settings.Change{EditWindowMinutes: new(15)})
	})
	done.Wait()
	w, err := service.Workspace(ctx)
	if errs[0] != nil || errs[1] != nil || err != nil || w.Name != "Acme" || w.EditWindowMinutes != 15 {
		t.Errorf("concurrent settings: %+v, %v, %v", w, errs, err)
	}
}

// An admin demoting another while that one disables the first leaves one
// admin as well.
func TestADemotionRacingADisableKeepsAnAdmin(t *testing.T) {
	store, service, ada, grace := twoAdmins(t)
	ctx := context.Background()
	as := func(u identity.User) context.Context {
		return identity.WithPrincipal(ctx, identity.Principal{UserID: u.ID, Role: identity.RoleAdmin, SessionID: uuid.New(), SignedInAt: time.Now()})
	}
	var done sync.WaitGroup
	errs := make([]error, 2)
	done.Go(func() {
		_, errs[0] = accounts.New(service, store).SetRole(as(ada.User), grace.User.ID, identity.RoleMember)
	})
	done.Go(func() { _, errs[1] = accounts.New(service, store).DisableUser(as(grace.User), ada.User.ID) })
	done.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Errorf("both or neither change went through: %v", errs)
	}
	if admins, err := store.LockAdmins(ctx); err != nil || len(admins) != 1 {
		t.Errorf("admins after the changes: %v, %v", admins, err)
	}
}

// twoAdmins is a service on PostgreSQL with the admins Ada and Grace.
func twoAdmins(t *testing.T) (*postgres.Store, *identity.Service, identity.SignedIn, identity.SignedIn) {
	t.Helper()
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, postgres.WithOutbox(outbox.NewWriter(outbox.Table(pool), func() {})))
	service, err := identity.NewService(store, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		settingsWith(identity.ScopeIdentityAdminRead, identity.ScopeIdentityAdminWrite))
	if err != nil {
		t.Fatal(err)
	}
	adaInvite, _ := invitations.New(service, store).Bootstrap(t.Context(), "ada@example.org", identity.RoleAdmin)
	ada, _ := register(t, accounts.New(service, store), adaInvite.Link, "Ada")
	graceInvite, _ := invitations.New(service, store).Bootstrap(t.Context(), "grace@example.org", identity.RoleAdmin)
	grace, _ := register(t, accounts.New(service, store), graceInvite.Link, "Grace")
	return store, service, ada, grace
}
