// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/provisioning"
)

// provisioningCases are what a provisioning.Store holds of provisioning
// connections and the accounts a provider manages.
var provisioningCases = cases{
	{"a provider has one connection, listed by its name, that records its syncs", connections},
	{"a provider manages an account under one external id, changed and removed", managedAccounts},
	{"a provider's accounts are paged by creation and filtered by address or id", managedPages},
	{"an address changes unless another account has it", userEmail},
	{"removing a provider or erasing an account takes its marks and connection", provisioningRemovals},
	{"the connections and the keyless accounts among ids come in one read each", agentReads},
}

func agentReads(t *testing.T, s Store) {
	ctx := t.Context()
	okta := oidc(t, s, "Okta", "https://okta.example", "aiyori")
	scim := connect(t, s, okta.ID, 1)
	workflow, tool := serviceAccount(t, s, "Workflow", 2), serviceAccount(t, s, "Tool", 3)
	if err := s.InsertKeylessAccount(ctx, workflow.ID, At(2)); err != nil {
		t.Fatal(err)
	}
	ids := []uuid.UUID{scim.AccountID, workflow.ID, tool.ID, uuid.NewV7()}
	connections := Must(s.ProvisioningAccountsAmong(ctx, ids))(t)
	if len(connections) != 1 || connections[0].AccountID != scim.AccountID || connections[0].ProviderName != "Okta" {
		t.Errorf("the connections among %v: %+v", ids, connections)
	}
	keyless := Must(s.KeylessAmong(ctx, ids))(t)
	if !slices.Equal(keyless, []uuid.UUID{workflow.ID}) {
		t.Errorf("the keyless among %v: %v", ids, keyless)
	}
	none := Must(s.KeylessAmong(ctx, nil))(t)
	if len(none) != 0 {
		t.Errorf("the keyless among none: %v", none)
	}
}

// serviceAccount stores a service account named name.
func serviceAccount(t *testing.T, s Store, name string, minute int) identity.User {
	t.Helper()
	return Insert(t, s, identity.User{
		ID: uuid.NewV7(), Kind: identity.KindService, DisplayName: name, Role: identity.RoleMember, Handle: Handle(), CreatedAt: At(minute),
	})
}

// connect stores p's provisioning connection with a new service account.
func connect(t *testing.T, s Store, providerID uuid.UUID, minute int) identity.ProvisioningAccount {
	t.Helper()
	a := identity.ProvisioningAccount{AccountID: serviceAccount(t, s, "SCIM", minute).ID, ProviderID: providerID, CreatedAt: At(minute)}
	if err := s.InsertProvisioningAccount(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	return a
}

// manage marks u as managed by providerID under external.
func manage(t *testing.T, s Store, u identity.User, providerID uuid.UUID, external string, minute int) identity.Managed {
	t.Helper()
	m := identity.Managed{UserID: u.ID, ProviderID: providerID, ExternalID: external, CreatedAt: At(minute), UpdatedAt: At(minute)}
	if err := s.InsertManagedAccount(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	return m
}

func connections(t *testing.T, s Store) {
	ctx := t.Context()
	zitadel, okta := oidc(t, s, "Zitadel", "https://id.example", "aiyori"), oidc(t, s, "Okta", "https://okta.example", "aiyori")
	z, o := connect(t, s, zitadel.ID, 1), connect(t, s, okta.ID, 2)
	err := s.InsertProvisioningAccount(ctx, identity.ProvisioningAccount{AccountID: serviceAccount(t, s, "Again", 3).ID, ProviderID: zitadel.ID, CreatedAt: At(3)})
	if !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a second connection: %v, want ErrConflict", err)
	}
	all := Must(s.ProvisioningAccounts(ctx))(t)
	if len(all) != 2 || all[0].AccountID != o.AccountID || all[0].ProviderName != "Okta" || all[1].AccountID != z.AccountID || !all[1].CreatedAt.Equal(At(1)) {
		t.Errorf("connections %+v, want by provider name", all)
	}
	if got := Must(s.ProvisioningAccountsOfProvider(ctx, zitadel.ID))(t); !slices.Equal(got, []uuid.UUID{z.AccountID}) {
		t.Errorf("zitadel's %v", got)
	}
	failure := "PATCH /Users: 400"
	for _, sync := range []struct {
		minute  int
		failure *string
	}{{4, nil}, {5, &failure}, {6, nil}} {
		if err := s.RecordProvisioningSync(ctx, z.AccountID, At(sync.minute), sync.failure); err != nil {
			t.Fatal(err)
		}
	}
	got := Must(s.ProvisioningAccountOf(ctx, z.AccountID))(t)
	if got.ProviderID != zitadel.ID || got.ProviderName != "Zitadel" || got.LastSyncAt == nil || !got.LastSyncAt.Equal(At(6)) ||
		got.LastErrorAt == nil || !got.LastErrorAt.Equal(At(5)) || got.LastError != failure {
		t.Errorf("after three syncs %+v", got)
	}
	if err := s.DeleteProvisioningAccount(ctx, z.AccountID); err != nil {
		t.Fatal(err)
	}
	_, err = s.ProvisioningAccountOf(ctx, z.AccountID)
	NotFound(t, "a deleted connection", err)
	NotFound(t, "a deleted connection deleted again", s.DeleteProvisioningAccount(ctx, z.AccountID))
}

func managedAccounts(t *testing.T, s Store) {
	ctx := t.Context()
	p := oidc(t, s, "Okta", "https://okta.example", "aiyori")
	dana, eli, fay := Person(t, s, "Dana", 1), Person(t, s, "Eli", 2), Person(t, s, "Fay", 3)
	m := manage(t, s, dana, p.ID, "00u1", 4)
	manage(t, s, eli, p.ID, "00u2", 5)
	err := s.InsertManagedAccount(ctx, identity.Managed{UserID: fay.ID, ProviderID: p.ID, ExternalID: "00u1", CreatedAt: At(6), UpdatedAt: At(6)})
	if !errors.Is(err, identity.ErrConflict) {
		t.Errorf("an external id twice: %v, want ErrConflict", err)
	}
	if got := Must(s.ManagedAccount(ctx, dana.ID))(t); got.ProviderID != p.ID || got.ExternalID != "00u1" || got.DisabledByProvider || got.TitleManaged ||
		got.RemovedAt != nil || !got.CreatedAt.Equal(At(4)) || !got.UpdatedAt.Equal(At(4)) {
		t.Errorf("read back %+v, want %+v", got, m)
	}
	_, err = s.ManagedAccount(ctx, fay.ID)
	NotFound(t, "an unmanaged account", err)
	m.ExternalID, m.DisabledByProvider, m.TitleManaged, m.RemovedAt, m.UpdatedAt = "00u9", true, true, new(At(7)), At(7)
	if err := s.UpdateManagedAccount(ctx, m); err != nil {
		t.Fatal(err)
	}
	got := Must(s.ManagedAccount(ctx, dana.ID))(t)
	if got.ExternalID != "00u9" || !got.DisabledByProvider || !got.TitleManaged ||
		got.RemovedAt == nil || !got.RemovedAt.Equal(At(7)) || !got.UpdatedAt.Equal(At(7)) {
		t.Errorf("changed %+v", got)
	}
	taken := Must(s.ManagedAccount(ctx, eli.ID))(t)
	taken.ExternalID = "00u9"
	if err := s.UpdateManagedAccount(ctx, taken); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("an external id of a removed account: %v, want ErrConflict", err)
	}
	if err := s.ClearDisabledByProvider(ctx, dana.ID); err != nil || Must(s.ManagedAccount(ctx, dana.ID))(t).DisabledByProvider {
		t.Errorf("not cleared: %v", err)
	}
	if got := Must(s.ManagedOf(ctx, p.ID, []uuid.UUID{dana.ID, eli.ID, fay.ID}))(t); !slices.Equal(got, []uuid.UUID{eli.ID}) {
		t.Errorf("managed of %v, want eli's alone (dana's removed)", got)
	}
	managers := Must(s.Managers(ctx, []uuid.UUID{dana.ID, eli.ID, fay.ID}))(t)
	if len(managers) != 1 || managers[eli.ID] != (identity.Manager{Provider: "Okta"}) {
		t.Errorf("managers %+v", managers)
	}
	if err := s.DeleteManagedAccount(ctx, dana.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.ManagedAccount(ctx, dana.ID)
	NotFound(t, "a released account", err)
}

func managedPages(t *testing.T, s Store) {
	ctx := t.Context()
	p, other := oidc(t, s, "Okta", "https://okta.example", "aiyori"), oidc(t, s, "ID", "https://id.example", "aiyori")
	var want []uuid.UUID
	for i, name := range []string{"Cy", "Ada", "Bob", "Dan"} {
		u := Person(t, s, name, i)
		m := manage(t, s, u, p.ID, "ext-"+name, 10-i)
		want = append([]uuid.UUID{m.UserID}, want...)
	}
	removed := manage(t, s, Person(t, s, "Rex", 5), p.ID, "ext-Rex", 0)
	removed.RemovedAt = new(At(1))
	if err := s.UpdateManagedAccount(ctx, removed); err != nil {
		t.Fatal(err)
	}
	manage(t, s, Person(t, s, "Oz", 6), other.ID, "ext-Oz", 0)
	userIDs := func(ms []identity.Managed) []uuid.UUID {
		out := []uuid.UUID{}
		for _, m := range ms {
			out = append(out, m.UserID)
		}
		return out
	}
	page, total := must2(s.ManagedAccounts(ctx, p.ID, provisioning.UserQuery{Offset: 1, Limit: 2}))(t)
	if total != 4 || !slices.Equal(userIDs(page), want[1:3]) {
		t.Errorf("page %v of %d, want %v of 4", userIDs(page), total, want[1:3])
	}
	page, total = must2(s.ManagedAccounts(ctx, p.ID, provisioning.UserQuery{Email: "bob@example.org", Limit: 10}))(t)
	if total != 1 || len(page) != 1 || page[0].ExternalID != "ext-Bob" {
		t.Errorf("by address %+v of %d", page, total)
	}
	page, total = must2(s.ManagedAccounts(ctx, p.ID, provisioning.UserQuery{ExternalID: "ext-Cy", Limit: 10}))(t)
	if total != 1 || len(page) != 1 || page[0].ExternalID != "ext-Cy" {
		t.Errorf("by external id %+v of %d", page, total)
	}
}

func userEmail(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := Person(t, s, "Ada", 1), Person(t, s, "Bob", 2)
	if err := s.SetUserEmail(ctx, ada.ID, bob.Email); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("another's address: %v, want ErrConflict", err)
	}
	if confirmed := Must(s.EmailConfirmed(ctx, ada.ID))(t); confirmed {
		t.Error("an address nobody confirmed counts as confirmed")
	}
	if err := s.ConfirmEmail(ctx, ada.ID, "ada.old@example.org", At(3)); err != nil {
		t.Fatal(err)
	}
	if confirmed := Must(s.EmailConfirmed(ctx, ada.ID))(t); confirmed {
		t.Error("a link to an address the account no longer has confirmed its address")
	}
	if err := s.ConfirmEmail(ctx, ada.ID, ada.Email, At(3)); err != nil {
		t.Fatal(err)
	}
	if confirmed := Must(s.EmailConfirmed(ctx, ada.ID))(t); !confirmed {
		t.Error("a confirmed address is not")
	}
	if err := s.SetUserEmail(ctx, ada.ID, "ada.l@example.org"); err != nil {
		t.Fatal(err)
	}
	if confirmed := Must(s.EmailConfirmed(ctx, ada.ID))(t); confirmed {
		t.Error("an address a provider changed is still confirmed")
	}
	if got := Must(s.UserByEmail(ctx, "ada.l@example.org"))(t); got.ID != ada.ID {
		t.Errorf("by the new address %v", got.ID)
	}
	_, err := s.UserByEmail(ctx, ada.Email)
	NotFound(t, "the old address", err)
}

func provisioningRemovals(t *testing.T, s Store) {
	ctx := t.Context()
	p, other := oidc(t, s, "Okta", "https://okta.example", "aiyori"), oidc(t, s, "ID", "https://id.example", "aiyori")
	dana, eli := Person(t, s, "Dana", 1), Person(t, s, "Eli", 2)
	manage(t, s, dana, p.ID, "00u1", 3)
	manage(t, s, eli, other.ID, "00u2", 3)
	connect(t, s, p.ID, 4)
	kept := connect(t, s, other.ID, 4)
	if err := s.DeleteSignOnProvider(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	_, err := s.ManagedAccount(ctx, dana.ID)
	NotFound(t, "a mark of a deleted provider", err)
	if all := Must(s.ProvisioningAccounts(ctx))(t); len(all) != 1 || all[0].AccountID != kept.AccountID {
		t.Errorf("connections %+v, want the other provider's", all)
	}
	if _, err := s.EraseUser(ctx, eli.ID, At(5)); err != nil {
		t.Fatal(err)
	}
	_, err = s.ManagedAccount(ctx, eli.ID)
	NotFound(t, "the mark of an erased account", err)
}
