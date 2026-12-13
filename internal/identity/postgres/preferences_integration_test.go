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
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres"
)

// Preferences as the app login: the first change inserts the defaults
// with it, later ones set only their fields, and two at once both hold.
func TestPreferencesAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool)
	ctx := context.Background()
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	user := identity.User{ID: uuid.New(), Kind: identity.KindService, DisplayName: "Bot", Role: identity.RoleMember, Handle: make([]byte, 32), CreatedAt: now}
	if err := store.InsertUser(ctx, user); err != nil {
		t.Fatal(err)
	}
	if _, err := store.PreferencesOf(ctx, user.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("before any change: %v", err)
	}
	if _, err := store.UpdatePreferences(ctx, user.ID, people.PreferencesChange{Theme: new("dark")}, now); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		_, _ = store.UpdatePreferences(ctx, user.ID, people.PreferencesChange{Language: new("es")}, now)
	})
	wg.Go(func() {
		_, _ = store.UpdatePreferences(ctx, user.ID, people.PreferencesChange{SendKey: new("modEnter")}, now)
	})
	wg.Wait()
	// The rest keep their defaults (identity.DefaultPreferences).
	want := identity.DefaultPreferences
	want.Theme, want.Language, want.SendKey = "dark", "es", "modEnter"
	if got, err := store.PreferencesOf(ctx, user.ID); err != nil || got != want {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
}
