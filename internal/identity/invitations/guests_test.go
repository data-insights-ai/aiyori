// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invitations_test

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
)

// Only admins invite guests, to 1 to 20 channels they read, for 1 to 365
// days; no other invitation names channels.
func TestGuestInvitationsNameChannelsTheAdminReadsAndAnEnd(t *testing.T) {
	readable := identitytest.Readable{}
	h := identitytest.NewStack(t, identity.WithChannels(readable))
	ada := h.Admin()
	bob := h.Member()
	mine, other := uuid.New(), uuid.New()
	readable[mine] = []uuid.UUID{ada.User.ID, bob.User.ID}
	tooLate := h.Now.AddDate(0, 0, invitations.MaxGuestDays+1)
	tooMany := make([]uuid.UUID, invitations.MaxGuestChannels+1)
	for i := range tooMany {
		tooMany[i] = uuid.New()
		readable[tooMany[i]] = []uuid.UUID{ada.User.ID}
	}
	cases := map[string]invitations.InviteRequest{
		"no channel":       {Role: identity.RoleGuest},
		"too many":         {Role: identity.RoleGuest, Guest: invitations.GuestTerms{ChannelIDs: tooMany}},
		"one not read":     {Role: identity.RoleGuest, Guest: invitations.GuestTerms{ChannelIDs: []uuid.UUID{mine, other}}},
		"too late":         {Role: identity.RoleGuest, Guest: invitations.GuestTerms{ChannelIDs: []uuid.UUID{mine}, Until: &tooLate}},
		"a member to some": {Role: identity.RoleMember, Guest: invitations.GuestTerms{ChannelIDs: []uuid.UUID{mine}}},
	}
	for name, row := range cases {
		row.Email = "guest@partner.example"
		res, err := h.Invitations.Invites(h.As(ada.Token), []invitations.InviteRequest{row})
		if err != nil || !errors.Is(res[0].Err, identity.ErrInvalidInput) {
			t.Errorf("%s: %v, %v", name, err, res[0].Err)
		}
	}
	_, err := h.Invitations.Invite(h.As(bob.Token), "guest@partner.example", identity.RoleGuest)
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member invites a guest: %v", err)
	}
	res, _ := h.Invitations.Invites(h.As(ada.Token), []invitations.InviteRequest{{Email: "guest@partner.example", Role: identity.RoleGuest,
		Guest: invitations.GuestTerms{ChannelIDs: []uuid.UUID{mine, mine}}}})
	if res[0].Err != nil || !res[0].Issued.Invite.GuestUntil.Equal(h.Now.Add(invitations.DefaultGuestDays*24*time.Hour)) ||
		len(res[0].Issued.Invite.ChannelIDs) != 1 {
		t.Errorf("a guest for the default time: %+v", res[0])
	}
	if _, err := h.Invitations.Bootstrap(t.Context(), "gus@partner.example", identity.RoleGuest); err == nil {
		t.Error("bootstrapped a guest")
	}
}

// A guest is recovered only by the operator, with `-role guest`: the
// invitation keeps the guest's end and channels, and redeeming it adds a
// passkey to the same account and changes neither its access nor who
// invited it. Another role for the guest's address is refused.
func TestTheOperatorRecoversAGuestWithItsTerms(t *testing.T) {
	readable := identitytest.Readable{}
	h := identitytest.NewStack(t, identity.WithChannels(readable))
	ada := h.Admin()
	asAda := h.As(ada.Token)
	channel := uuid.New()
	readable[channel] = []uuid.UUID{ada.User.ID}
	until := h.Now.AddDate(0, 0, 30)
	res, err := h.Invitations.Invites(asAda, []invitations.InviteRequest{{Email: "gus@partner.example", Role: identity.RoleGuest,
		Guest: invitations.GuestTerms{ChannelIDs: []uuid.UUID{channel}, Until: &until}}})
	if err != nil || res[0].Err != nil {
		t.Fatalf("invite the guest: %v, %v", err, res[0].Err)
	}
	gus, _ := h.Register(res[0].Issued.Link, "Gus")
	if _, err := h.Invitations.Invite(asAda, "gus@partner.example", identity.RoleGuest); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("an admin recovered a guest: %v, want ErrInvalidInput", err)
	}
	if _, err := h.Invitations.Bootstrap(t.Context(), "gus@partner.example", identity.RoleMember); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("the operator invited the guest as a member: %v, want ErrInvalidInput", err)
	}
	issued, err := h.Invitations.Bootstrap(t.Context(), "gus@partner.example", identity.RoleGuest)
	if err != nil || issued.Link == "" || !slices.Equal(issued.Invite.ChannelIDs, []uuid.UUID{channel}) ||
		issued.Invite.GuestUntil == nil || !issued.Invite.GuestUntil.Equal(until) {
		t.Fatalf("the operator's recovery of a guest: %+v, %v", issued, err)
	}
	if again, _ := h.Register(issued.Link, ""); again.User.ID != gus.User.ID {
		t.Errorf("the recovery signed in %v, want Gus", again.User.ID)
	}
	access, err := h.Store.GuestsOf(t.Context(), []uuid.UUID{gus.User.ID})
	if err != nil || len(access) != 1 || !access[0].ExpiresAt.Equal(until) || access[0].InvitedBy == nil || *access[0].InvitedBy != ada.User.ID {
		t.Errorf("the guest's access after the recovery: %+v, %v", access, err)
	}
}
