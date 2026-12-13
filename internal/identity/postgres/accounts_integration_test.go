// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres"
)

// The work role reads accounts as aiyori_work through identity.accounts:
// everything but the address and the WebAuthn handle.
func TestTheWorkLoginReadsAccountsWithoutAddressOrHandle(t *testing.T) {
	pool, name := testdb.New(t)
	ctx := t.Context()
	ada := identity.User{
		ID: uuid.NewV7(), Kind: identity.KindPerson, Email: "ada@example.org", DisplayName: "Ada",
		Role: identity.RoleAdmin, Handle: make([]byte, 32), CreatedAt: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC),
	}
	if err := postgres.NewStore(pool).InsertUser(ctx, ada); err != nil {
		t.Fatal(err)
	}
	work := postgres.NewStore(testdb.Pool(t, name, "aiyori_work"), postgres.WithAccountsOnly())
	got, err := work.UserByID(ctx, ada.ID)
	if err != nil || got.ID != ada.ID || got.Email != "" || got.Handle != nil ||
		got.DisplayName != "Ada" || got.Role != identity.RoleAdmin || !got.CreatedAt.Equal(ada.CreatedAt) {
		t.Errorf("by id: %+v, %v", got, err)
	}
	all, err := work.ListUsers(ctx)
	if err != nil || len(all) != 1 || all[0].Email != "" {
		t.Errorf("all: %+v, %v", all, err)
	}
	some, err := work.UsersByIDs(ctx, []uuid.UUID{ada.ID})
	if err != nil || !slices.EqualFunc(some, all, func(a, b identity.User) bool { return a.ID == b.ID && a.Email == "" }) {
		t.Errorf("by ids: %+v, %v", some, err)
	}
	// The admins, from the index, for the api and the work role alike.
	for _, store := range []*postgres.Store{postgres.NewStore(pool), work} {
		if ids, err := store.EnabledWithRole(ctx, identity.RoleAdmin); err != nil || !slices.Equal(ids, []uuid.UUID{ada.ID}) {
			t.Errorf("admins: %v, %v", ids, err)
		}
		if ids, err := store.EnabledWithRole(ctx, identity.RoleCompliance); err != nil || len(ids) != 0 {
			t.Errorf("compliance: %v, %v", ids, err)
		}
	}
	if _, err := postgres.NewStore(testdb.Pool(t, name, "aiyori_work")).UserByID(ctx, ada.ID); err == nil {
		t.Error("the work login read identity.users itself")
	}
}

// A person's own service accounts are read by the api's login from
// identity.users and by the work role's through identity.accounts; each
// login may read only its own, so each store is run as its login.
func TestEachLoginReadsAPersonsOwnServiceAccounts(t *testing.T) {
	pool, name := testdb.New(t)
	ctx := t.Context()
	app := postgres.NewStore(pool)
	ada := identity.User{
		ID: uuid.NewV7(), Kind: identity.KindPerson, Email: "ada@example.org", DisplayName: "Ada",
		Role: identity.RoleMember, Handle: make([]byte, 32), CreatedAt: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC),
	}
	grokHandle := make([]byte, 32)
	grokHandle[0] = 1 // the handle is unique: Ada's is all zeros
	grok := identity.User{
		ID: uuid.NewV7(), Kind: identity.KindService, DisplayName: "Grok", Role: identity.RoleMember,
		Handle: grokHandle, OwnerID: &ada.ID, CreatedAt: ada.CreatedAt,
	}
	for _, u := range []identity.User{ada, grok} {
		if err := app.InsertUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	work := postgres.NewStore(testdb.Pool(t, name, "aiyori_work"), postgres.WithAccountsOnly())
	for login, store := range map[string]*postgres.Store{"aiyori_app": app, "aiyori_work": work} {
		owned, err := store.ServiceAccountsOwnedBy(ctx, ada.ID)
		if err != nil || len(owned) != 1 || owned[0].ID != grok.ID || owned[0].OwnerID == nil || *owned[0].OwnerID != ada.ID {
			t.Errorf("%s: %+v, %v", login, owned, err)
		}
	}
	owned, err := work.ServiceAccountsOwnedBy(ctx, ada.ID)
	if err != nil || len(owned) != 1 || owned[0].Handle != nil {
		t.Errorf("the work role read the handle: %+v, %v", owned, err)
	}
}
