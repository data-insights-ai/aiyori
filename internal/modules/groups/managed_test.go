// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package groups_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/groupstest"
)

// providers names the providers and knows which provider manages which
// account.
type providers struct {
	names   map[uuid.UUID]string
	managed map[uuid.UUID]uuid.UUID
	// asked counts the questions which accounts a provider manages.
	asked *int
}

func (p providers) ProviderNames(context.Context) (map[uuid.UUID]string, error) { return p.names, nil }

func (p providers) ManagedOf(_ context.Context, provider uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	if p.asked != nil {
		*p.asked++
	}
	var out []uuid.UUID
	for _, id := range ids {
		if p.managed[id] == provider {
			out = append(out, id)
		}
	}
	return out, nil
}

// managedWorld is the groups service with a provider, Okta, managing
// own, and its connection acting.
func managedWorld(people groups.People, own map[uuid.UUID]bool) (*groups.Service, identity.ProvisioningAccount, context.Context) {
	provider := uuid.NewV7()
	managed := map[uuid.UUID]uuid.UUID{}
	for id := range own {
		managed[id] = provider
	}
	s := groups.NewService(groups.Ports{Store: groupstest.NewStore(), People: people, Workspace: &workspace{},
		Providers: providers{names: map[uuid.UUID]string{provider: "Okta"}, managed: managed},
		Now:       func() time.Time { return time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC) }})
	conn := identity.ProvisioningAccount{AccountID: uuid.NewV7(), ProviderID: provider}
	as := identity.WithPrincipal(context.Background(), identity.Principal{UserID: conn.AccountID, Role: identity.RoleMember, KeyID: uuid.NewV7()})
	return s, conn, as
}

// A provider's groups take only the accounts it manages: another
// provider's account and an admin's own account are refused, on create
// and on replace.
func TestAManagedGroupTakesOnlyItsProvidersAccounts(t *testing.T) {
	ada, theirs, admin := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	people := &groupstest.People{}
	people.Enable(ada, theirs, admin)
	s, conn, as := managedWorld(people, map[uuid.UUID]bool{ada: true})
	for name, id := range map[string]uuid.UUID{"another provider's account": theirs, "an admin it does not manage": admin} {
		_, err := s.CreateManaged(as, conn, groups.Managed{ExternalID: "x", DisplayName: "X", Members: []uuid.UUID{ada, id}})
		if !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("created with %s: %v", name, err)
		}
	}
	g, err := s.CreateManaged(as, conn, groups.Managed{ExternalID: "00g1", DisplayName: "Ops", Members: []uuid.UUID{ada}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.ReplaceManaged(as, conn, g.ID, groups.Managed{ExternalID: "00g1", DisplayName: "Ops", Members: []uuid.UUID{admin}})
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("replaced with an admin it does not manage: %v", err)
	}
}

// A page of a provider's groups asks identity once which of their members
// the provider manages, not once per group, and shows each group its own.
func TestAPageOfManagedGroupsAsksOnceForItsMembers(t *testing.T) {
	provider, ada, bob, gone := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	asked := 0
	manages := providers{managed: map[uuid.UUID]uuid.UUID{ada: provider, bob: provider, gone: provider}, asked: &asked}
	s := groups.NewService(groups.Ports{Store: groupstest.NewStore(), People: &groupstest.People{}, Workspace: &workspace{}, Providers: manages, Now: time.Now})
	conn := identity.ProvisioningAccount{AccountID: uuid.NewV7(), ProviderID: provider}
	want := map[string][]uuid.UUID{"A": {ada, bob}, "B": {bob}, "C": {}}
	for name, members := range map[string][]uuid.UUID{"A": {ada, gone, bob}, "B": {gone, bob}, "C": nil} {
		if _, err := s.CreateManaged(t.Context(), conn, groups.Managed{ExternalID: name, DisplayName: name, Members: members}); err != nil {
			t.Fatal(err)
		}
	}
	delete(manages.managed, gone)
	asked = 0
	page, total, err := s.ManagedGroups(t.Context(), conn, groups.ManagedQuery{Limit: groups.MaxPage})
	if err != nil || total != len(want) || asked != 1 {
		t.Fatalf("%d groups, %v, asked %d times; want 3 and once", total, err, asked)
	}
	for _, g := range page {
		if !slices.Equal(g.Members, want[g.DisplayName]) {
			t.Errorf("%s has %v, want %v", g.DisplayName, g.Members, want[g.DisplayName])
		}
	}
}

func TestAManagedGroupChangesOnlyThroughItsProvider(t *testing.T) {
	ada, bob, disabled := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	people := &groupstest.People{}
	people.Enable(ada, bob)
	s, conn, as := managedWorld(people, map[uuid.UUID]bool{ada: true, bob: true, disabled: true})
	g, err := s.CreateManaged(as, conn, groups.Managed{ExternalID: "00g1", DisplayName: "Back End", Members: []uuid.UUID{ada, disabled}})
	if err != nil {
		t.Fatal(err)
	}
	if g.Handle != "back-end" || len(g.Members) != 2 || g.ManagedByName != "Okta" {
		t.Fatalf("created %+v", g)
	}
	admin := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleAdmin, SessionID: uuid.NewV7()})
	if seen, err := s.Group(admin, g.ID); err != nil || len(seen.Members) != 1 {
		t.Fatalf("the directory shows %+v, %v; want only the enabled member", seen, err)
	}
	if _, err := s.Update(admin, g.ID, groups.Change{DisplayName: new("Mine")}); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("an admin renamed a managed group: %v", err)
	}
	if err := s.Delete(admin, g.ID); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("an admin deleted a managed group: %v", err)
	}
	other := identity.ProvisioningAccount{AccountID: uuid.NewV7(), ProviderID: uuid.NewV7()}
	if _, err := s.ManagedGroup(as, other, g.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("another provider found it: %v", err)
	}
	g, err = s.ReplaceManaged(as, conn, g.ID, groups.Managed{ExternalID: "00g1", DisplayName: "Back End", Members: []uuid.UUID{bob}})
	if err != nil || len(g.Members) != 1 || g.Members[0] != bob {
		t.Fatalf("replaced %+v, %v", g, err)
	}
	twin, err := s.CreateManaged(as, conn, groups.Managed{ExternalID: "00g2", DisplayName: "back end"})
	if err != nil || twin.Handle != "back-end-2" {
		t.Fatalf("a second group of the name: %+v, %v", twin, err)
	}
	if _, err := s.CreateManaged(as, conn, groups.Managed{ExternalID: "00g1", DisplayName: "Again"}); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("the provider's id twice: %v", err)
	}
	if err := s.DeleteManaged(as, conn, g.ID); err != nil {
		t.Fatal(err)
	}
}

// A provider's group name is cleaned, never refused, so a membership
// change always goes through; without anything visible the group keeps
// its name, and a new group needs one.
func TestAManagedGroupsNameNeverStopsAMembershipChange(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	people := &groupstest.People{}
	people.Enable(ada, bob)
	s, conn, as := managedWorld(people, map[uuid.UUID]bool{ada: true, bob: true})
	g, err := s.CreateManaged(as, conn, groups.Managed{ExternalID: "00g1", DisplayName: "Ops\u202e\u200b", Members: []uuid.UUID{ada, bob}})
	if err != nil || g.DisplayName != "Ops" {
		t.Fatalf("created %+v, %v", g, err)
	}
	g, err = s.ReplaceManaged(as, conn, g.ID, groups.Managed{ExternalID: "00g1", DisplayName: "Ops\u2066", Members: []uuid.UUID{ada}})
	if err != nil || g.DisplayName != "Ops" || len(g.Members) != 1 {
		t.Fatalf("a member removed: %+v, %v", g, err)
	}
	g, err = s.ReplaceManaged(as, conn, g.ID, groups.Managed{ExternalID: "00g1", DisplayName: "\u3164\u200b", Members: nil})
	if err != nil || g.DisplayName != "Ops" || len(g.Members) != 0 {
		t.Fatalf("nothing visible: %+v, %v", g, err)
	}
	if _, err := s.CreateManaged(as, conn, groups.Managed{ExternalID: "00g2", DisplayName: "\u200b"}); !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("a new group without a name: %v", err)
	}
}

// add is a provider's PATCH that adds a member to the group as it is.
func add(id uuid.UUID) func(groups.Managed) (groups.Managed, error) {
	return func(m groups.Managed) (groups.Managed, error) {
		m.Members = append(m.Members, id)
		return m, nil
	}
}

// A disabled member stays in a managed group until the provider takes them
// out, so they are in it when they are enabled again: a change of others
// keeps them, and so does a PUT of what the provider read.
func TestAManagedGroupKeepsItsDisabledMembers(t *testing.T) {
	ada, bob, cyd := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	people := &groupstest.People{}
	people.Enable(ada, bob, cyd)
	s, conn, as := managedWorld(people, map[uuid.UUID]bool{ada: true, bob: true, cyd: true})
	g, err := s.CreateManaged(as, conn, groups.Managed{ExternalID: "g", DisplayName: "Ops", Members: []uuid.UUID{ada}})
	if err != nil {
		t.Fatal(err)
	}
	people.Disable(ada)
	if _, err := s.ChangeManaged(as, conn, g.ID, add(bob)); err != nil {
		t.Fatal(err)
	}
	read, err := s.ManagedGroup(as, conn, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	put := groups.Managed{ExternalID: "g", DisplayName: "Ops", Members: append(read.Members, cyd)}
	if _, err := s.ReplaceManaged(as, conn, g.ID, put); err != nil {
		t.Fatal(err)
	}
	people.Enable(ada)
	seen, err := s.GroupMembers(t.Context(), []uuid.UUID{g.ID})
	if err != nil || len(seen[g.ID]) != 3 {
		t.Errorf("members %v, %v; want ada, enabled again, with bob and cyd", seen[g.ID], err)
	}
	out, err := s.ReplaceManaged(as, conn, g.ID, groups.Managed{ExternalID: "g", DisplayName: "Ops", Members: []uuid.UUID{bob}})
	if err != nil || len(out.Members) != 1 {
		t.Errorf("the provider took ada and cyd out: %+v, %v", out, err)
	}
}

// A member the provider no longer manages is not listed to it, stops no
// change of the others and goes with the next one; one it never managed is
// not taken.
func TestAMemberTheProviderNoLongerManagesStopsNoChange(t *testing.T) {
	ada, bob, admin := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	people := &groupstest.People{}
	people.Enable(ada, bob, admin)
	own := map[uuid.UUID]bool{ada: true, bob: true}
	s, conn, as := managedWorld(people, own)
	g, err := s.CreateManaged(as, conn, groups.Managed{ExternalID: "g", DisplayName: "Ops", Members: []uuid.UUID{ada}})
	if err != nil {
		t.Fatal(err)
	}
	delete(s.Ports().Providers.(providers).managed, ada)
	if read, total, err := s.ManagedGroups(as, conn, groups.ManagedQuery{Limit: 10}); err != nil || total != 1 || len(read[0].Members) != 0 {
		t.Errorf("the provider reads %+v, %v; want no member", read, err)
	}
	g, err = s.ChangeManaged(as, conn, g.ID, add(bob))
	if err != nil || !slices.Equal(g.Members, []uuid.UUID{bob}) {
		t.Errorf("bob added, ada gone: %+v, %v", g, err)
	}
	if _, err := s.ChangeManaged(as, conn, g.ID, add(admin)); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("an account the provider does not manage: %v", err)
	}
}
