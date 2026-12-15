// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The service's flows against the real schema, as the app login: every
// query, constraint and grant they need.
// settingsWith are the core's settings in a test that offer only scopes.
func settingsWith(scopes ...string) identity.Settings {
	return identity.Settings{PublicURL: &url.URL{Scheme: "https", Host: "chat.example"}, Scopes: scopes, Limits: identitytest.Limits}
}

func TestIdentityFlowsAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	store := postgres.NewStore(pool, postgres.WithOutbox(outbox.NewWriter(outbox.Table(pool), func() {})))
	service, err := identity.NewService(store, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		settingsWith(identity.ScopeIdentityRead, identity.ScopeIdentityAdminRead, identity.ScopeIdentityAdminWrite),
		identity.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	invite, err := invitations.New(service, store).Bootstrap(ctx, "ada@example.org", identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	admin, credentialID := register(t, accounts.New(service, store), invite.Link, "Ada")
	asAdmin := principal(t, service, admin.Token)

	// The second use of an invitation fails in the database, too.
	if _, err := accounts.New(service, store).BeginRegistration(ctx, mustFragment(t, invite.Link), "Eve", "Laptop"); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("reused invitation: %v", err)
	}

	start, err := accounts.New(service, store).BeginLogin(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	answer := identitytest.Answer{Challenge: identitytest.Challenge(start.Options), CredentialID: credentialID, Handle: admin.User.Handle}
	phone, err := accounts.New(service, store).FinishLogin(ctx, start.CeremonyID, answer.Encode(), "phone")
	if err != nil {
		t.Fatal(err)
	}

	devices, err := sessions.New(service, store).Sessions(asAdmin)
	if err != nil || len(devices) != 2 {
		t.Fatalf("sessions %v, %v", devices, err)
	}
	now = now.Add(10 * time.Minute) // past the touch interval: Authenticate writes
	if _, err := service.Authenticate(ctx, phone.Token); err != nil {
		t.Fatal(err)
	}
	if err := sessions.New(service, store).RevokeAllSessions(asAdmin); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, phone.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("after sign-out everywhere: %v", err)
	}
	users, err := people.New(service, store).Users(asAdmin, people.UserQuery{})
	if err != nil || len(users.Items) != 1 || users.Items[0].Email != "ada@example.org" {
		t.Errorf("users %v, %v", users, err)
	}
}

func register(t *testing.T, s *accounts.Service, link, name string) (identity.SignedIn, []byte) {
	t.Helper()
	start, err := s.BeginRegistration(context.Background(), mustFragment(t, link), name, "Laptop")
	if err != nil {
		t.Fatal(err)
	}
	credentialID := []byte("credential of " + name)
	answer := identitytest.Answer{Challenge: identitytest.Challenge(start.Options), CredentialID: credentialID, Handle: identitytest.Handle(start.Options)}
	signedIn, err := s.FinishRegistration(context.Background(), start.CeremonyID, answer.Encode(), "Firefox")
	if err != nil {
		t.Fatal(err)
	}
	return signedIn, credentialID
}

func principal(t *testing.T, s *identity.Service, token string) context.Context {
	t.Helper()
	p, err := s.Authenticate(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	return identity.WithPrincipal(context.Background(), p)
}

func mustFragment(t *testing.T, link string) string {
	t.Helper()
	if link == "" {
		t.Fatal("no link was mailed")
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	return u.Fragment
}
