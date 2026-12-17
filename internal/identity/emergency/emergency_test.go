// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package emergency_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/waysin"
)

type harness struct {
	*identitytest.Stack
	log       *audittest.Recorder
	emergency *emergency.Service
	signOns   *signon.Service
	readable  identitytest.Readable
	// ended are the accounts whose sessions ended (WithSessionsEnded).
	ended *[]uuid.UUID
	ada   identity.SignedIn
	asAda context.Context
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	log, ended, readable := &audittest.Recorder{}, &[]uuid.UUID{}, identitytest.Readable{}
	s := identitytest.NewStack(t, identity.WithAudit(log), identity.WithChannels(readable),
		identity.WithSessionsEnded(func(_ context.Context, user uuid.UUID) { *ended = append(*ended, user) }))
	h := &harness{Stack: s, log: log, ended: ended, readable: readable,
		emergency: emergency.New(s.Service, s.Store), signOns: signon.New(s.Service, s.Store)}
	h.ada = s.Admin()
	h.asAda = s.As(h.ada.Token)
	return h
}

// person registers someone with role through the operator's invitation and
// returns them with their passkey's credential.
func (h *harness) person(email string, role identity.Role) (identity.SignedIn, []byte) {
	h.T.Helper()
	invite, err := h.Invitations.Bootstrap(context.Background(), email, role)
	if err != nil {
		h.T.Fatal(err)
	}
	return h.Register(invite.Link, email)
}

// guest registers a guest whom Ada invites to a channel she reads.
func (h *harness) guest() identity.SignedIn {
	channel := uuid.New()
	h.readable[channel] = []uuid.UUID{h.ada.User.ID}
	return h.Guest(h.ada.Token, 30, channel)
}

func (h *harness) set(ids ...uuid.UUID) {
	h.T.Helper()
	if _, err := h.emergency.Set(h.asAda, ids); err != nil {
		h.T.Fatal(err)
	}
}

func (h *harness) ssoOnly() {
	h.T.Helper()
	if _, err := h.signOns.UpdateSignOnRules(h.asAda, identity.SignOnRules{SSOOnly: true}); err != nil {
		h.T.Fatal(err)
	}
}

func (h *harness) passkeysOf(id uuid.UUID) int {
	h.T.Helper()
	passkeys, err := h.Store.PasskeysOfUser(context.Background(), id)
	if err != nil {
		h.T.Fatal(err)
	}
	return len(passkeys)
}

func (h *harness) signedIn(token string) bool {
	_, err := h.Service.Authenticate(context.Background(), token)
	return err == nil
}

// pendingInvites issues a member's invitation by Ada, a guest's and the
// operator's for Ada, and returns their tokens.
func (h *harness) pendingInvites() (member, guest, operator string) {
	h.T.Helper()
	m, err := h.Invitations.Invite(h.asAda, "frank@example.org", identity.RoleMember)
	if err != nil {
		h.T.Fatal(err)
	}
	channel := uuid.New()
	h.readable[channel] = []uuid.UUID{h.ada.User.ID}
	until := h.Now.AddDate(0, 0, 30)
	g, err := h.Invitations.Invites(h.asAda, []invitations.InviteRequest{{Email: "gail@partner.example", Role: identity.RoleGuest,
		Guest: invitations.GuestTerms{ChannelIDs: []uuid.UUID{channel}, Until: &until}}})
	if err != nil || g[0].Err != nil {
		h.T.Fatalf("a guest's invitation: %v, %+v", err, g)
	}
	o, err := h.Invitations.Bootstrap(context.Background(), h.ada.User.Email, identity.RoleAdmin)
	if err != nil {
		h.T.Fatal(err)
	}
	return h.Token(m.Link), h.Token(g[0].Issued.Link), h.Token(o.Link)
}

// Turning "SSO only" on ends the passkey sessions and deletes the passkeys
// of members and of admins who are no emergency account, revokes the
// members' invitations and refuses new ones; guests and the emergency
// accounts keep theirs, and the counts are audited.
func TestTurningSSOOnlyOnLeavesOnlyEmergencyAndGuestPasskeys(t *testing.T) {
	h := newHarness(t)
	erin, erinKey := h.person("erin@example.org", identity.RoleMember)
	grace, _ := h.person("grace@example.org", identity.RoleAdmin)
	gus := h.guest()
	member, guest, operator := h.pendingInvites()
	h.set(h.ada.User.ID)
	if effect, err := h.emergency.Effect(h.asAda); err != nil || effect != (emergency.Effect{Sessions: 2, Passkeys: 2, Invitations: 1, UnlinkedMembers: 1}) {
		t.Errorf("the effect told beforehand: %+v, %v", effect, err)
	}
	h.ssoOnly()

	for _, gone := range []identity.SignedIn{erin, grace} {
		if h.passkeysOf(gone.User.ID) != 0 || h.signedIn(gone.Token) || !slices.Contains(*h.ended, gone.User.ID) {
			t.Errorf("%s keeps a passkey or its session", gone.User.Email)
		}
	}
	for _, kept := range []identity.SignedIn{h.ada, gus} {
		if h.passkeysOf(kept.User.ID) != 1 || !h.signedIn(kept.Token) {
			t.Errorf("%s lost a passkey or its session", kept.User.Email)
		}
	}
	if _, err := h.Login(erinKey, erin.User.Handle); err == nil {
		t.Error("a member signed in with a deleted passkey")
	}
	if _, err := h.Accounts.BeginRegistration(context.Background(), member, "Frank", "Laptop"); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("a member's pending invitation: %v", err)
	}
	for _, kept := range []string{guest, operator} {
		if _, err := h.Accounts.BeginRegistration(context.Background(), kept, "Kept", "Laptop"); err != nil {
			t.Errorf("a guest's or the operator's invitation was refused: %v", err)
		}
	}
	if _, err := h.Invitations.Invite(h.asAda, "hans@example.org", identity.RoleMember); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a member invited under SSO only: %v", err)
	}
	entries := h.log.Entries()
	i := slices.IndexFunc(entries, func(e audit.Entry) bool { return e.Action == audit.SignOnRulesUpdated })
	want := map[string]string{"ssoOnly": "true", "sessions": "2", "passkeys": "2", "invitations": "1"}
	if i < 0 || !maps.Equal(entries[i].Details, want) {
		t.Errorf("audited %+v, want %v", entries, want)
	}
}

// Turning it on holds the rules, then the passkeys, then the admins, the
// lock order, and refuses without an emergency account.
func TestSSOOnlyNeedsAnEmergencyAccountAndKeepsTheLockOrder(t *testing.T) {
	h := newHarness(t)
	if _, err := h.signOns.UpdateSignOnRules(h.asAda, identity.SignOnRules{SSOOnly: true}); !errors.Is(err, waysin.ErrNoEmergencyAccess) {
		t.Fatalf("SSO only without emergency accounts: %v", err)
	}
	h.set(h.ada.User.ID)
	var calls []string
	h.Store.TraceLocks(func(call string) { calls = append(calls, call) })
	h.ssoOnly()
	want := []string{"LockSignOnRules", "LockPasskeys", "LockAdmins"}
	if len(calls) < len(want) || !slices.Equal(calls[:len(want)], want) {
		t.Errorf("calls %v, want %v first", calls, want)
	}
}

// Under "SSO only" the last enabled emergency account with a passkey is
// neither demoted, disabled, erased nor taken off the list; with another
// one beside it, a demoted one leaves the list with its passkeys.
func TestTheLastEmergencyAccountStays(t *testing.T) {
	h := newHarness(t)
	grace, _ := h.person("grace@example.org", identity.RoleAdmin)
	asGrace := h.As(grace.Token)
	h.set(h.ada.User.ID)
	h.ssoOnly()
	ada := h.ada.User.ID
	if _, err := h.Accounts.SetRole(asGrace, ada, identity.RoleMember); !errors.Is(err, waysin.ErrNoEmergencyAccess) {
		t.Errorf("demoting the last one: %v", err)
	}
	if _, err := h.Accounts.DisableUser(asGrace, ada); !errors.Is(err, waysin.ErrNoEmergencyAccess) {
		t.Errorf("disabling the last one: %v", err)
	}
	if err := records.New(h.Service, h.Store).EraseAccount(asGrace, ada); !errors.Is(err, waysin.ErrNoEmergencyAccess) {
		t.Errorf("erasing the last one: %v", err)
	}
	if _, err := h.emergency.Set(h.asAda, nil); !errors.Is(err, waysin.ErrNoEmergencyAccess) {
		t.Errorf("emptying the list: %v", err)
	}
}

func TestADemotedEmergencyAccountLeavesWithItsPasskeys(t *testing.T) {
	h := newHarness(t)
	grace, _ := h.person("grace@example.org", identity.RoleAdmin)
	asGrace := h.As(grace.Token)
	ada := h.ada.User.ID
	h.set(ada, grace.User.ID)
	h.ssoOnly()
	if _, err := h.Accounts.SetRole(asGrace, ada, identity.RoleMember); err != nil {
		t.Fatalf("demoting one of two: %v", err)
	}
	if listed, _ := h.emergency.List(asGrace); !slices.Equal(listed, []uuid.UUID{grace.User.ID}) {
		t.Errorf("the list after the demotion: %v", listed)
	}
	if h.passkeysOf(ada) != 0 || h.signedIn(h.ada.Token) {
		t.Error("the demoted member kept a passkey or its session")
	}
}

func TestSetNamesEnabledAdminsWithAPasskey(t *testing.T) {
	h := newHarness(t)
	bob, _ := h.person("bob@example.org", identity.RoleMember)
	grace, _ := h.person("grace@example.org", identity.RoleAdmin)
	olga, _ := h.person("olga@example.org", identity.RoleAdmin)
	for name, ids := range map[string][]uuid.UUID{
		"a member":  {bob.User.ID},
		"nobody":    {uuid.New()},
		"three":     {h.ada.User.ID, grace.User.ID, olga.User.ID},
		"one twice": {h.ada.User.ID, h.ada.User.ID},
	} {
		if _, err := h.emergency.Set(h.asAda, ids); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := h.emergency.Set(h.As(bob.Token), []uuid.UUID{h.ada.User.ID}); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member named them: %v", err)
	}
	h.set(h.ada.User.ID, grace.User.ID)
	last := h.log.Entries()[len(h.log.Entries())-1]
	if last.Action != audit.SignOnEmergencyChanged || last.Details["userIds"] != h.ada.User.ID.String()+","+grace.User.ID.String() {
		t.Errorf("not audited: %+v", last)
	}
}

// Under "SSO only" whoever is taken off the list loses their passkeys and
// the sessions they started; a guest's passkeys are allowed throughout.
func TestUnderSSOOnlyLeavingTheListEndsThePasskeys(t *testing.T) {
	h := newHarness(t)
	grace, graceKey := h.person("grace@example.org", identity.RoleAdmin)
	h.set(h.ada.User.ID, grace.User.ID)
	h.ssoOnly()
	if _, err := h.Login(graceKey, grace.User.Handle); err != nil {
		t.Fatalf("an emergency account signed in: %v", err)
	}
	h.set(h.ada.User.ID)
	if h.passkeysOf(grace.User.ID) != 0 || h.signedIn(grace.Token) {
		t.Error("grace kept a passkey or its session")
	}
	if err := emergency.PasskeysAllowed(t.Context(), h.Store, uuid.New(), identity.RoleGuest); err != nil {
		t.Errorf("a guest's passkey: %v", err)
	}
	if err := emergency.PasskeysAllowed(t.Context(), h.Store, grace.User.ID, identity.RoleAdmin); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("an admin off the list: %v", err)
	}
}

// Under "SSO only" the operator's invitation registers a passkey only for
// an emergency account, checked again when the registration finishes.
func TestUnderSSOOnlyTheOperatorInvitesOnlyEmergencyAccounts(t *testing.T) {
	h := newHarness(t)
	grace, _ := h.person("grace@example.org", identity.RoleAdmin)
	early, err := h.Invitations.Bootstrap(context.Background(), grace.User.Email, identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	start, err := h.Accounts.BeginRegistration(context.Background(), h.Token(early.Link), "", "Laptop")
	if err != nil {
		t.Fatal(err)
	}
	h.set(h.ada.User.ID)
	h.ssoOnly()
	if _, _, err := h.Finish(start); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a registration begun before SSO only finished: %v", err)
	}
	for _, who := range []struct {
		email string
		role  identity.Role
	}{{grace.User.Email, identity.RoleAdmin}, {"hans@example.org", identity.RoleMember}} {
		invite, err := h.Invitations.Bootstrap(context.Background(), who.email, who.role)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.Accounts.BeginRegistration(context.Background(), h.Token(invite.Link), "Hans", "Laptop"); !errors.Is(err, identity.ErrForbidden) {
			t.Errorf("the operator's invitation for %s: %v", who.email, err)
		}
	}
	invite, err := h.Invitations.Bootstrap(context.Background(), h.ada.User.Email, identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	h.Register(invite.Link, "Ada")
	if h.passkeysOf(h.ada.User.ID) != 2 {
		t.Error("the emergency account got no passkey from the operator's invitation")
	}
}
