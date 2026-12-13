// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

// A search marks what the caller may add as the directory does: Carla is
// never offered Bob's own assistant, Bob and the admin are.
func TestCarlasSearchNeverOffersBobsAssistantForAdding(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	invite, _ := h.Invitations.Invite(h.As(ada.Token), "bob@example.org", identity.RoleMember)
	bob, _ := h.Register(invite.Link, "Bob")
	invite, _ = h.Invitations.Invite(h.As(ada.Token), "carla@example.org", identity.RoleMember)
	carla, _ := h.Register(invite.Link, "Carla Reyes")
	_, err := serviceaccounts.New(h.Service, h.Store).CreateAssistantAccount(t.Context(), serviceaccounts.NewAssistantAccount{
		ID: uuid.NewV7(), DisplayName: "Bob's Notes", OwnerID: &bob.User.ID, CreatedBy: bob.User.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	for who, want := range map[string]bool{carla.Token: false, bob.Token: true, ada.Token: true} {
		found, err := h.People.SearchDirectory(h.As(who), "bob", 0)
		if err != nil || len(found) != 2 {
			t.Fatalf("search: %+v, %v", found, err)
		}
		for _, e := range found {
			if e.Kind == identity.KindAssistant && e.Addable != want {
				t.Errorf("%s may add Bob's assistant: %v, want %v", e.DisplayName, e.Addable, want)
			}
			if e.Kind == identity.KindPerson && !e.Addable {
				t.Errorf("Bob is not addable")
			}
		}
	}
}

func TestDirectoryEntriesNameTheAccountsAskedForDisabledOnesToo(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	bob := h.Member()
	invite, _ := h.Invitations.Invite(h.As(ada.Token), "eve@example.org", identity.RoleMember)
	eve, _ := h.Register(invite.Link, "Eve")
	if _, err := h.Accounts.DisableUser(h.As(ada.Token), eve.User.ID); err != nil {
		t.Fatal(err)
	}
	entries, err := h.People.DirectoryEntries(h.As(bob.Token), []uuid.UUID{eve.User.ID, ada.User.ID, uuid.NewV7()})
	if err != nil || len(entries) != 2 {
		t.Fatalf("entries %+v, %v; want eve and ada, not the unknown id", entries, err)
	}
	byName := map[string]identity.Person{}
	for _, e := range entries {
		if e.Email != "" {
			t.Errorf("an address in %+v", e)
		}
		byName[e.DisplayName] = e
	}
	if e := byName["Eve"]; !e.Disabled || e.Addable {
		t.Errorf("eve %+v: want disabled and not addable", e)
	}
	if e := byName[ada.User.DisplayName]; e.Disabled || !e.Addable {
		t.Errorf("ada %+v", e)
	}
	if _, err := h.People.DirectoryEntries(h.As(bob.Token), nil); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("no ids: %v", err)
	}
	if _, err := h.People.DirectoryEntries(h.As(bob.Token), make([]uuid.UUID, people.MaxDirectoryEntries+1)); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("too many ids: %v", err)
	}
	if _, err := h.People.DirectoryEntries(context.Background(), []uuid.UUID{ada.User.ID}); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("anonymous: %v", err)
	}
}

// The start of an address would spell addresses out letter by letter, so
// only a caller acting as admin, who lists them anyway, may search by it.
func TestOnlyAnAdminMatchesTheStartOfAnAddress(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	invite, _ := h.Invitations.Invite(h.As(ada.Token), "grace@example.org", identity.RoleMember)
	grace, _ := h.Register(invite.Link, "Grace Hopper")
	for _, probe := range []string{"admin@", "admin@example.or", "ad%"} {
		if found, err := h.People.SearchDirectory(h.As(grace.Token), probe, 0); err != nil || len(found) != 0 {
			t.Errorf("a member probed %q: %+v, %v", probe, found, err)
		}
	}
	found, err := h.People.SearchDirectory(h.As(ada.Token), "grace@exa", 0)
	if err != nil || len(found) != 1 || found[0].DisplayName != "Grace Hopper" {
		t.Errorf("an admin searched an address prefix: %+v, %v", found, err)
	}
}

func TestTheDirectorySearchFindsByNameWordAndAddress(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	invite, _ := h.Invitations.Invite(h.As(ada.Token), "grace@example.org", identity.RoleMember)
	grace, _ := h.Register(invite.Link, "Grace Hopper")
	invite, _ = h.Invitations.Invite(h.As(ada.Token), "eve@example.org", identity.RoleMember)
	eve, _ := h.Register(invite.Link, "Eve Hopper")
	if _, err := h.Accounts.DisableUser(h.As(ada.Token), eve.User.ID); err != nil {
		t.Fatal(err)
	}
	as := h.As(grace.Token)
	for query, want := range map[string]string{"gra": "Grace Hopper", "HOP": "Grace Hopper", "ada a": "Ada Admin", "Admin@Example.org": "Ada Admin"} {
		found, err := h.People.SearchDirectory(as, query, 0)
		if err != nil || len(found) != 1 || found[0].DisplayName != want {
			t.Errorf("search %q: %+v, %v; want only %s", query, found, err, want)
			continue
		}
		if found[0].Email != "" {
			t.Errorf("search %q returned an address", query)
		}
	}
	if found, _ := h.People.SearchDirectory(as, "ad", 1); len(found) != 1 {
		t.Errorf("limit 1: %d entries", len(found))
	}
	if found, _ := h.People.SearchDirectory(as, "dmin", 0); len(found) != 0 {
		t.Errorf("the middle of a word matched: %+v", found)
	}
	// Too short, or text PostgreSQL refuses (not UTF-8, NUL), is no query.
	for _, query := range []string{"  ", "a", "ad\xff", "ad\x00a"} {
		if _, err := h.People.SearchDirectory(as, query, 0); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("query %q: %v, want ErrInvalidInput", query, err)
		}
	}
	if _, err := h.People.SearchDirectory(context.Background(), "ad", 0); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("anonymous: %v", err)
	}
}

func TestTheDirectoryShowsNamesNotAddresses(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	bob := h.Member()
	invite, _ := h.Invitations.Invite(h.As(ada.Token), "eve@example.org", identity.RoleMember)
	eve, _ := h.Register(invite.Link, "Eve")
	if _, err := h.Accounts.DisableUser(h.As(ada.Token), eve.User.ID); err != nil {
		t.Fatal(err)
	}
	entries, err := h.People.Directory(h.As(bob.Token))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("%d entries, want ada and bob (eve is disabled)", len(entries))
	}
	for _, e := range entries {
		if e.Email != "" || e.DisplayName == "" {
			t.Errorf("entry %+v", e)
		}
	}
	if _, err := h.People.Directory(context.Background()); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("anonymous: %v", err)
	}
}

func TestOnlyAdminsListAccounts(t *testing.T) {
	h := newHarness(t)
	admin := h.Admin()
	invite, _ := h.Invitations.Invite(h.As(admin.Token), "bob@example.org", identity.RoleMember)
	bob, _ := h.Register(invite.Link, "Bob")

	users, err := h.People.Users(h.As(admin.Token), people.UserQuery{})
	if err != nil || len(users.Items) != 2 {
		t.Errorf("admin lists %d accounts, %v", len(users.Items), err)
	}
	if _, err := h.People.Users(h.As(bob.Token), people.UserQuery{}); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("member lists accounts: %v, want ErrForbidden", err)
	}
}
