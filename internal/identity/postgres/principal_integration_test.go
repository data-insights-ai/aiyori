// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres"
)

// The work role rebuilds the asker of an assistant's answer as the work
// login: with the key they asked with, a guest by their term, and without
// reading a key's secret.
func TestTheWorkLoginRebuildsTheAsker(t *testing.T) {
	pool, name := testdb.New(t)
	ctx := t.Context()
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	app := postgres.NewStore(pool)
	ada := identity.User{
		ID: uuid.NewV7(), Kind: identity.KindPerson, Email: "ada@example.org", DisplayName: "Ada",
		Role: identity.RoleMember, Handle: make([]byte, 32), CreatedAt: now,
	}
	gus := identity.User{
		ID: uuid.NewV7(), Kind: identity.KindPerson, Email: "gus@example.org", DisplayName: "Gus",
		Role: identity.RoleGuest, Handle: bytes.Repeat([]byte{1}, 32), CreatedAt: now,
	}
	channel := uuid.NewV7()
	live := identity.APIKey{
		ID: uuid.NewV7(), UserID: ada.ID, Name: "cli", SecretHash: make([]byte, 32), Scopes: []string{identity.ScopeIdentityRead},
		Channels: []uuid.UUID{channel}, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}
	revoked := identity.APIKey{
		ID: uuid.NewV7(), UserID: ada.ID, Name: "old", SecretHash: make([]byte, 32), Scopes: live.Scopes, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}
	for _, err := range []error{
		app.InsertUser(ctx, ada), app.InsertUser(ctx, gus), app.AdmitGuest(ctx, identity.Guest{UserID: gus.ID, ExpiresAt: now.Add(time.Hour), CreatedAt: now}),
		app.InsertAPIKey(ctx, live), app.InsertAPIKey(ctx, revoked), app.RevokeAPIKey(ctx, revoked.ID, ada.ID, now),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	work := testdb.Pool(t, name, "aiyori_work")
	service, err := identity.NewService(postgres.NewStore(work, postgres.WithAccountsOnly()), identitytest.NewCeremonies(), &identitytest.Authenticator{},
		settingsWith(identity.ScopeIdentityRead), identity.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}

	got, err := service.PrincipalOf(ctx, ada.ID, live.ID)
	if err != nil || got.UserID != ada.ID || got.KeyID != live.ID || !slices.Equal(got.Scopes, live.Scopes) || !slices.Equal(got.Channels, live.Channels) {
		t.Errorf("with a live key: %+v, %v", got, err)
	}
	_, err = service.PrincipalOf(ctx, ada.ID, revoked.ID)
	if !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("with a revoked key: %v", err)
	}
	got, err = service.PrincipalOf(ctx, gus.ID, uuid.UUID{})
	if err != nil || got.UserID != gus.ID || got.Role != identity.RoleGuest {
		t.Errorf("a guest: %+v, %v", got, err)
	}
	for _, sql := range []string{"SELECT secret_hash FROM identity.api_keys", "SELECT name FROM identity.api_keys", "SELECT invited_by FROM identity.guests"} {
		if _, err := work.Pool().Exec(ctx, sql); err == nil {
			t.Errorf("%s as the work login succeeded", sql)
		}
	}
}
