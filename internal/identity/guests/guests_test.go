// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package guests_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/guests"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

type harness struct {
	*identitytest.Stack
	Guests   *guests.Service
	Log      *audittest.Recorder
	Readable identitytest.Readable
	Channel  uuid.UUID
	Ada      identity.SignedIn
}

// newHarness has Ada, an admin who reads one channel.
func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{Log: &audittest.Recorder{}, Readable: identitytest.Readable{}, Channel: uuid.New()}
	h.Stack = identitytest.NewStack(t, identity.WithAudit(h.Log), identity.WithChannels(h.Readable))
	h.Guests = guests.New(h.Service, h.Store)
	h.Ada = h.Admin()
	h.Readable[h.Channel] = []uuid.UUID{h.Ada.User.ID}
	return h
}

func TestAcceptingAGuestsInvitationAdmitsItToItsChannelsUntilItsEnd(t *testing.T) {
	h := newHarness(t)
	gus := h.Guest(h.Ada.Token, 30, h.Channel)
	if gus.User.Role != identity.RoleGuest {
		t.Fatalf("role %q", gus.User.Role)
	}
	if !slices.Contains(h.Store.Events(), identity.GuestAdmittedEvent(gus.User.ID)) {
		t.Errorf("no guest.admitted: %+v", h.Store.Events())
	}
	ids, err := h.Guests.Channels(context.Background(), gus.User.ID)
	if err != nil || !slices.Equal(ids, []uuid.UUID{h.Channel}) {
		t.Errorf("channels %v, %v", ids, err)
	}
	if ids, err := h.Guests.Channels(context.Background(), h.Ada.User.ID); err != nil || ids != nil {
		t.Errorf("a member's guest channels: %v, %v", ids, err)
	}
	listed, err := h.Store.GuestsOf(context.Background(), []uuid.UUID{gus.User.ID, h.Ada.User.ID})
	if err != nil || len(listed) != 1 || !listed[0].ExpiresAt.Equal(h.Now.AddDate(0, 0, 30)) || *listed[0].InvitedBy != h.Ada.User.ID {
		t.Errorf("guests %+v, %v", listed, err)
	}
}

func TestTheSweepDisablesAGuestWhoseTimeIsUp(t *testing.T) {
	h := newHarness(t)
	gus := h.Guest(h.Ada.Token, 2, h.Channel)
	bob := h.Member()
	if n, err := h.Guests.DisableExpired(context.Background()); err != nil || n != 0 {
		t.Fatalf("before the end: %d, %v", n, err)
	}
	h.Advance(49 * time.Hour)
	if n, err := h.Guests.DisableExpired(context.Background()); err != nil || n != 1 {
		t.Fatalf("after the end: %d, %v", n, err)
	}
	if u, _ := h.Store.UserByID(context.Background(), gus.User.ID); !u.Disabled {
		t.Error("the guest is still enabled")
	}
	if u, _ := h.Store.UserByID(context.Background(), bob.User.ID); u.Disabled {
		t.Error("the sweep disabled a member")
	}
	if _, err := h.Service.Authenticate(context.Background(), gus.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("the guest's session outlived its end: %v", err)
	}
	if e := h.Log.Last(t); e.Action != audit.UserDisabled || e.Details["reason"] != "guest_expired" {
		t.Errorf("audit %+v", e)
	}
	if n, err := h.Guests.DisableExpired(context.Background()); err != nil || n != 0 {
		t.Errorf("a second round: %d, %v", n, err)
	}
}

func TestAdminsExtendAGuestFromASessionWithinTheBounds(t *testing.T) {
	h := newHarness(t)
	gus := h.Guest(h.Ada.Token, 2, h.Channel)
	bob := h.Member()
	later := h.Now.AddDate(0, 0, 60)
	if _, err := h.Guests.UpdateGuest(h.As(bob.Token), gus.User.ID, later); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
	if _, err := h.Guests.UpdateGuest(h.As(h.Ada.Token), bob.User.ID, later); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a member is no guest: %v", err)
	}
	for _, until := range []time.Time{h.Now.Add(time.Hour), h.Now.AddDate(0, 0, 366)} {
		if _, err := h.Guests.UpdateGuest(h.As(h.Ada.Token), gus.User.ID, until); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("until %v: %v", until, err)
		}
	}
	u, err := h.Guests.UpdateGuest(h.As(h.Ada.Token), gus.User.ID, later)
	if err != nil || !u.GuestUntil.Equal(later) {
		t.Fatalf("extend: %+v, %v", u, err)
	}
	if e := h.Log.Last(t); e.Action != audit.GuestExtended || e.Actor != h.Ada.User.ID {
		t.Errorf("audit %+v", e)
	}
	h.Advance(49 * time.Hour)
	if n, _ := h.Guests.DisableExpired(context.Background()); n != 0 {
		t.Error("the sweep disabled an extended guest")
	}
}

// A guest's end holds to the minute: past it, its session, the work it
// left (PrincipalOf) and its realtime connection (Usable) are refused
// before the sweep disables it.
func TestAGuestsEndHoldsBeforeTheSweep(t *testing.T) {
	h := newHarness(t)
	end := h.Now.AddDate(0, 0, 2)
	gus := h.Guest(h.Ada.Token, 2, h.Channel)
	p, err := h.Service.Authenticate(context.Background(), gus.Token)
	if err != nil {
		t.Fatalf("before the end: %v", err)
	}
	if !p.Until.Equal(end) {
		t.Errorf("the session lasts until %v, not the end of access %v, for its realtime token", p.Until, end)
	}
	h.Advance(48*time.Hour + time.Minute)
	if _, err := h.Service.Authenticate(context.Background(), gus.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("a session past the end: %v", err)
	}
	if _, err := h.Service.PrincipalOf(context.Background(), gus.User.ID, uuid.UUID{}); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("work left past the end: %v", err)
	}
	if _, err := h.Service.Admit(context.Background(), gus.User.ID, uuid.UUID{}, uuid.UUID{}); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("realtime still admits it past the end: %v", err)
	}
	if _, err := h.Service.Authenticate(context.Background(), h.Ada.Token); err != nil {
		t.Errorf("a member's session: %v", err)
	}
}

// The sweep goes on round after round until a round finds fewer guests
// than ExpiredRound, so a backlog is disabled at once.
func TestTheSweepDisablesEveryExpiredGuestInRounds(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	ended := h.Now.Add(-time.Hour)
	for i := range guests.ExpiredRound + 1 {
		u := identity.User{
			ID: uuid.NewV7(), Kind: identity.KindPerson, Email: fmt.Sprintf("g%d@partner.example", i), DisplayName: "G",
			Role: identity.RoleGuest, Handle: []byte{byte(i)}, CreatedAt: ended,
		}
		if err := h.Store.InsertUser(ctx, u); err != nil {
			t.Fatal(err)
		}
		if err := h.Store.AdmitGuest(ctx, identity.Guest{UserID: u.ID, ExpiresAt: ended, CreatedAt: ended}); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := h.Guests.DisableExpired(ctx); err != nil || n != guests.ExpiredRound+1 {
		t.Errorf("disabled %d, %v", n, err)
	}
}
