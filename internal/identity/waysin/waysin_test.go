// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package waysin_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
)

func admin(t *testing.T, store *identitytest.Store) identity.User {
	t.Helper()
	u := identity.User{ID: uuid.New(), Kind: identity.KindPerson, Role: identity.RoleAdmin, DisplayName: "Admin"}
	if err := store.InsertUser(t.Context(), u); err != nil {
		t.Fatal(err)
	}
	return u
}

// The last enabled admin stays; with a second one, either may go.
func TestKeepsAnotherAdmin(t *testing.T) {
	store := identitytest.NewStore()
	ada := admin(t, store)
	err := waysin.KeepsAnotherAdmin(t.Context(), store, ada)
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("the last admin: %v", err)
	}
	admin(t, store)
	err = waysin.KeepsAnotherAdmin(t.Context(), store, ada)
	if err != nil {
		t.Errorf("with another admin: %v", err)
	}
}

// Under "SSO only" an admin goes only while an emergency account with a
// passkey remains.
func TestKeepsEmergencyAccessUnderSSOOnly(t *testing.T) {
	ctx := t.Context()
	store := identitytest.NewStore()
	ada, grace := admin(t, store), admin(t, store)
	if err := store.UpdateSignOnRules(ctx, identity.SignOnRules{SSOOnly: true}); err != nil {
		t.Fatal(err)
	}
	err := waysin.KeepsAnotherAdmin(ctx, store, ada)
	if !errors.Is(err, waysin.ErrNoEmergencyAccess) {
		t.Fatalf("no emergency account: %v", err)
	}
	if err := store.SetEmergencyAccounts(ctx, []uuid.UUID{grace.ID}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := store.InsertPasskey(ctx, identity.Passkey{ID: uuid.New(), UserID: grace.ID}); err != nil {
		t.Fatal(err)
	}
	err = waysin.KeepsAnotherAdmin(ctx, store, ada)
	if err != nil {
		t.Errorf("an emergency account with a passkey: %v", err)
	}
	err = waysin.KeepsAnotherAdmin(ctx, store, grace)
	if !errors.Is(err, waysin.ErrNoEmergencyAccess) {
		t.Errorf("the emergency account itself: %v", err)
	}
}
