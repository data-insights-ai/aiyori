// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// accountsCases are what an identity.Store holds of accounts.
var accountsCases = cases{
	{"an address is one account's; accounts without one share none", addresses},
	{"an account is found by id, ids, handle and address, else ErrNotFound", lookups},
	{"accounts are listed by name; the enabled people of a role by id", listings},
	{"a person's role and an account's disabling change, an unknown one's not", roleAndDisabled},
	{"an owner's enabled accounts are disabled with them", ownedDisabled},
	{"members are counted at each instant while enabled", membersAt},
}

func addresses(t *testing.T, s Store) {
	ada := Person(t, s, "Ada", 1)
	twin := newPerson("Ada", 2)
	if err := s.InsertUser(t.Context(), twin); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a second account of %s: %v, want ErrConflict", ada.Email, err)
	}
	if !Must(s.AnyAccount(t.Context()))(t) {
		t.Error("no account after one was stored")
	}
	assistant(t, s, "Bot", ada.ID, &ada.ID, 3)
	assistant(t, s, "Bit", ada.ID, nil, 4)
}

func lookups(t *testing.T, s Store) {
	ctx := t.Context()
	if Must(s.AnyAccount(ctx))(t) {
		t.Error("an account in an empty store")
	}
	ada, bob := Person(t, s, "Ada", 1), Person(t, s, "Bob", 2)
	bot := assistant(t, s, "Bot", ada.ID, &ada.ID, 3)
	if got := Must(s.UserByID(ctx, ada.ID))(t); got.Email != ada.Email || got.DisplayName != "Ada" || got.Role != identity.RoleMember ||
		got.Kind != identity.KindPerson || !got.CreatedAt.Equal(ada.CreatedAt) || string(got.Handle) != string(ada.Handle) || got.Disabled {
		t.Errorf("by id: %+v", got)
	}
	if got := Must(s.UserByID(ctx, bot.ID))(t); got.OwnerID == nil || *got.OwnerID != ada.ID || got.Initials != "B" || got.Email != "" {
		t.Errorf("the assistant by id: %+v", got)
	}
	_, err := s.UserByID(ctx, uuid.NewV7())
	NotFound(t, "an unknown id", err)
	got := ids(Must(s.UsersByIDs(ctx, []uuid.UUID{bob.ID, bot.ID, uuid.NewV7()}))(t))
	slices.SortFunc(got, uuid.UUID.Compare)
	if want := []uuid.UUID{bob.ID, bot.ID}; !slices.Equal(got, want) {
		t.Errorf("by ids: %v, want %v", got, want)
	}
	if got := Must(s.UserByHandle(ctx, ada.Handle))(t); got.ID != ada.ID {
		t.Errorf("by handle: %v", got.ID)
	}
	_, err = s.UserByHandle(ctx, bot.Handle)
	NotFound(t, "an assistant by handle", err)
	if got := Must(s.UserByEmail(ctx, bob.Email))(t); got.ID != bob.ID {
		t.Errorf("by address: %v", got.ID)
	}
	_, err = s.UserByEmail(ctx, "nobody@example.org")
	NotFound(t, "an unknown address", err)
}

func listings(t *testing.T, s Store) {
	ctx := t.Context()
	cy, ada := Person(t, s, "Cy", 1), Person(t, s, "Ada", 2)
	bot := assistant(t, s, "Bot", cy.ID, nil, 3)
	if got, want := ids(Must(s.ListUsers(ctx))(t)), []uuid.UUID{ada.ID, bot.ID, cy.ID}; !slices.Equal(got, want) {
		t.Errorf("listed %v, want by name %v", got, want)
	}
	admins := []uuid.UUID{Person(t, s, "Eve", 4).ID, Person(t, s, "Dan", 5).ID, Person(t, s, "Fay", 6).ID}
	for _, id := range admins {
		if err := s.SetUserRole(ctx, id, identity.RoleAdmin); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetUserDisabled(ctx, admins[2], new(At(7))); err != nil {
		t.Fatal(err)
	}
	enabled := Must(s.EnabledWithRole(ctx, identity.RoleAdmin))(t)
	want := slices.SortedFunc(slices.Values(admins[:2]), uuid.UUID.Compare)
	if !slices.Equal(enabled, want) {
		t.Errorf("enabled admins %v, want by id %v", enabled, want)
	}
}

func roleAndDisabled(t *testing.T, s Store) {
	ctx := t.Context()
	ada := Person(t, s, "Ada", 1)
	if err := s.SetUserRole(ctx, ada.ID, identity.RoleGuest); err != nil {
		t.Fatal(err)
	}
	if err := s.SetUserDisabled(ctx, ada.ID, new(At(2))); err != nil {
		t.Fatal(err)
	}
	if got := Must(s.UserByID(ctx, ada.ID))(t); got.Role != identity.RoleGuest || !got.Disabled {
		t.Errorf("a disabled guest: %+v", got)
	}
	if err := s.SetUserDisabled(ctx, ada.ID, nil); err != nil {
		t.Fatal(err)
	}
	if Must(s.UserByID(ctx, ada.ID))(t).Disabled {
		t.Error("still disabled after enabling")
	}
	for _, want := range []bool{true, false} {
		if err := s.SetClaimable(ctx, ada.ID, want); err != nil {
			t.Fatal(err)
		}
		if got := Must(s.Claimable(ctx, ada.ID))(t); got != want {
			t.Errorf("claimable %v, want %v", got, want)
		}
	}
	for i, c := range []struct {
		id        uuid.UUID
		at, since time.Time
		want      bool
	}{{ada.ID, At(5), At(4), true}, {ada.ID, At(6), At(4), false}, {ada.ID, At(7), At(5), true}, {uuid.NewV7(), At(7), At(5), false}} {
		if got := Must(s.MarkSignOnRefused(ctx, c.id, c.at, c.since))(t); got != c.want {
			t.Errorf("refusal %d told %v, want %v", i, got, c.want)
		}
	}
	bot := assistant(t, s, "Bot", ada.ID, &ada.ID, 3)
	NotFound(t, "an assistant's role", s.SetUserRole(ctx, bot.ID, identity.RoleAdmin))
	NotFound(t, "an unknown account's role", s.SetUserRole(ctx, uuid.NewV7(), identity.RoleAdmin))
	NotFound(t, "an unknown account disabled", s.SetUserDisabled(ctx, uuid.NewV7(), new(At(4))))
}

func ownedDisabled(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := Person(t, s, "Ada", 1), Person(t, s, "Bob", 2)
	mine, gone := assistant(t, s, "Bot", ada.ID, &ada.ID, 3), assistant(t, s, "Bit", ada.ID, &ada.ID, 4)
	theirs := assistant(t, s, "Bat", bob.ID, &bob.ID, 5)
	if err := s.SetUserDisabled(ctx, gone.ID, new(At(6))); err != nil {
		t.Fatal(err)
	}
	if got := Must(s.DisableAccountsOwnedBy(ctx, ada.ID, At(7)))(t); !slices.Equal(got, []uuid.UUID{mine.ID}) {
		t.Errorf("disabled %v, want the enabled %v alone", got, mine.ID)
	}
	if !Must(s.UserByID(ctx, mine.ID))(t).Disabled || Must(s.UserByID(ctx, theirs.ID))(t).Disabled {
		t.Error("the owner's assistant enabled, or another's disabled")
	}
}

func membersAt(t *testing.T, s Store) {
	ctx := t.Context()
	ada, bob := Person(t, s, "Ada", 10), Person(t, s, "Bob", 20)
	assistant(t, s, "Bot", ada.ID, &ada.ID, 5)
	if err := s.SetUserDisabled(ctx, bob.ID, new(At(30))); err != nil {
		t.Fatal(err)
	}
	instants := []time.Time{At(0), At(10), At(15), At(25), At(30), At(40)}
	if got, want := Must(s.MembersAt(ctx, instants))(t), []int{0, 0, 1, 2, 2, 1}; !slices.Equal(got, want) {
		t.Errorf("members %v, want %v", got, want)
	}
}
