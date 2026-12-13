// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// guestsCases are what a guests.Store holds of guests' access.
var guestsCases = cases{
	{"a guest's access is stored, set anew and forgotten", guestAccess},
	{"the enabled guests whose access ended are found, the longest ended first", expiredGuests},
	{"a guest's channels are those of the guest invitation it accepted last", guestChannels},
}

// guest stores a guest named name whose access ends at minute.
func guest(t *testing.T, s Store, name string, invitedBy uuid.UUID, ends int) identity.User {
	t.Helper()
	u := newPerson(name, 1)
	u.Role = identity.RoleGuest
	insert(t, s, u)
	if err := s.AdmitGuest(t.Context(), identity.Guest{UserID: u.ID, ExpiresAt: at(ends), InvitedBy: &invitedBy, CreatedAt: at(2)}); err != nil {
		t.Fatal(err)
	}
	return u
}

func guestAccess(t *testing.T, s Store) {
	ctx := t.Context()
	ada := person(t, s, "Ada", 1)
	gus := guest(t, s, "Gus", ada.ID, 100)
	got := must(s.GuestsOf(ctx, []uuid.UUID{gus.ID, ada.ID, uuid.NewV7()}))(t)
	if len(got) != 1 || got[0].UserID != gus.ID || !got[0].ExpiresAt.Equal(at(100)) || got[0].InvitedBy == nil || *got[0].InvitedBy != ada.ID ||
		!got[0].CreatedAt.Equal(at(2)) {
		t.Errorf("the guests: %+v", got)
	}
	if err := s.AdmitGuest(ctx, identity.Guest{UserID: gus.ID, ExpiresAt: at(200), InvitedBy: &ada.ID, CreatedAt: at(3)}); err != nil {
		t.Fatal(err)
	}
	if got := must(s.GuestsOf(ctx, []uuid.UUID{gus.ID}))(t); len(got) != 1 || !got[0].ExpiresAt.Equal(at(200)) || !got[0].CreatedAt.Equal(at(2)) {
		t.Errorf("admitted again: %+v", got)
	}
	if err := s.SetGuestExpiry(ctx, gus.ID, at(300)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.GuestsOf(ctx, []uuid.UUID{gus.ID}))(t); len(got) != 1 || !got[0].ExpiresAt.Equal(at(300)) {
		t.Errorf("a new end: %+v", got)
	}
	notFound(t, "a member's end set", s.SetGuestExpiry(ctx, ada.ID, at(300)))
	if err := s.DeleteGuest(ctx, gus.ID); err != nil {
		t.Fatal(err)
	}
	if got := must(s.GuestsOf(ctx, []uuid.UUID{gus.ID}))(t); len(got) != 0 {
		t.Errorf("forgotten: %+v", got)
	}
}

func expiredGuests(t *testing.T, s Store) {
	ctx := t.Context()
	ada := person(t, s, "Ada", 1)
	later, earlier := guest(t, s, "Gus", ada.ID, 20), guest(t, s, "Gia", ada.ID, 10)
	guest(t, s, "Gil", ada.ID, 40)
	disabled, promoted := guest(t, s, "Gem", ada.ID, 5), guest(t, s, "Guy", ada.ID, 5)
	if err := s.SetUserDisabled(ctx, disabled.ID, new(at(6))); err != nil {
		t.Fatal(err)
	}
	if err := s.SetUserRole(ctx, promoted.ID, identity.RoleMember); err != nil {
		t.Fatal(err)
	}
	if got := must(s.ExpiredGuests(ctx, at(9)))(t); len(got) != 0 {
		t.Errorf("before any end: %v", got)
	}
	if got, want := must(s.ExpiredGuests(ctx, at(20)))(t), []uuid.UUID{earlier.ID, later.ID}; !slices.Equal(got, want) {
		t.Errorf("ended %v, want %v", got, want)
	}
}

func guestChannels(t *testing.T, s Store) {
	ctx := t.Context()
	ada := person(t, s, "Ada", 1)
	gus := guest(t, s, "Gus", ada.ID, 1000)
	_, err := s.GuestChannels(ctx, gus.ID)
	notFound(t, "channels without an invitation", err)
	accept := func(email string, minute int, channels []uuid.UUID) {
		i := identity.Invite{ID: uuid.NewV7(), Email: email, Role: identity.RoleGuest, TokenHash: handle(), CreatedBy: &ada.ID, CreatedAt: at(minute),
			ExpiresAt: at(minute + 60), ChannelIDs: channels, GuestUntil: new(at(1000))}
		if err := s.InsertInvite(ctx, i); err != nil {
			t.Fatal(err)
		}
		if err := s.AcceptInvite(ctx, i.ID, gus.ID, at(minute+1)); err != nil {
			t.Fatal(err)
		}
	}
	first, last := []uuid.UUID{uuid.NewV7()}, []uuid.UUID{uuid.NewV7(), uuid.NewV7()}
	accept(gus.Email, 2, first)
	accept(gus.Email, 4, last)
	if got := must(s.GuestChannels(ctx, gus.ID))(t); !slices.Equal(got, last) {
		t.Errorf("channels %v, want the last invitation's %v", got, last)
	}
}
