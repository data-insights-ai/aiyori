// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package accounts_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/externalagents"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
)

// opsKey asks for a key with the admin scopes of identity.
var opsKey = identity.NewAPIKey{Name: "ops", Scopes: []string{identity.ScopeIdentityAdminRead, identity.ScopeIdentityAdminWrite}}

func TestAdminsChangeRolesAndADemotionEndsTheKeys(t *testing.T) {
	log := &audittest.Recorder{}
	h := newHarness(t, identity.WithAudit(log))
	ada := h.Admin()
	bob := h.Member()
	promoted, err := h.Accounts.SetRole(h.As(ada.Token), bob.User.ID, identity.RoleAdmin)
	if err != nil || promoted.Role != identity.RoleAdmin {
		t.Fatalf("promote: %+v, %v", promoted, err)
	}
	events := h.Store.Events()
	if !slices.Contains(events, identity.Event{Type: identity.RoleChanged, Topic: identity.UserTopic(bob.User.ID), UserID: bob.User.ID}) {
		t.Errorf("bob hears nothing of his role: %+v", events)
	} else if !slices.Contains(events, identity.ProfileEvent(bob.User.ID)) {
		t.Errorf("the admins' list of people hears nothing of it: %+v", events)
	}
	key, err := keys.New(h.Service, h.Store).CreateMyAPIKey(h.As(bob.Token), opsKey)
	if err != nil {
		t.Fatalf("an admin's key: %v", err)
	}
	if _, err := h.Accounts.SetRole(h.As(ada.Token), bob.User.ID, identity.RoleMember); err != nil {
		t.Fatal(err)
	}
	if _, err := h.AsKey(key.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("the admin key outlived the demotion: %v", err)
	}
	// The demotion revoked it: bob's open pages hear of it (creating
	// it was the first).
	heard := 0
	for _, e := range h.Store.Events() {
		if e == identity.APIKeysEvent(bob.User.ID) {
			heard++
		}
	}
	if heard != 2 {
		t.Errorf("bob heard %d of 2 key changes", heard)
	}
	if e := log.Last(t); e.Action != audit.UserRoleChanged || e.Target != "users/"+bob.User.ID.String() ||
		e.Details["from"] != "admin" || e.Details["to"] != "member" || e.Actor != ada.User.ID {
		t.Errorf("audit %+v", e)
	}
}

// A compliance account's keys may carry the holds' scopes, which only
// that role carries: kept past a demotion, they would manage legal holds
// again once the person is made compliance again.
func TestADemotionFromComplianceEndsTheKeys(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	invite, err := h.Invitations.Invite(h.As(ada.Token), "carla@example.org", identity.RoleCompliance)
	if err != nil {
		t.Fatal(err)
	}
	carla, _ := h.Register(invite.Link, "Carla")
	key, err := keys.New(h.Service, h.Store).CreateMyAPIKey(h.As(carla.Token), identity.NewAPIKey{Name: "holds", Scopes: []string{identity.ScopeIdentityRead}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Accounts.SetRole(h.As(ada.Token), carla.User.ID, identity.RoleMember); err != nil {
		t.Fatal(err)
	}
	if _, err := h.AsKey(key.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("the compliance key outlived the demotion: %v", err)
	}
}

func TestRolesAreChangedByAnotherAdminFromASession(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	bob := h.Member()
	if _, err := h.Accounts.SetRole(h.As(ada.Token), ada.User.ID, identity.RoleMember); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("own role: %v", err)
	}
	if _, err := h.Accounts.SetRole(h.As(bob.Token), ada.User.ID, identity.RoleMember); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member: %v", err)
	}
	key, _ := keys.New(h.Service, h.Store).CreateMyAPIKey(h.As(ada.Token), opsKey)
	ctx, _ := h.AsKey(key.Token)
	if _, err := h.Accounts.SetRole(ctx, bob.User.ID, identity.RoleAdmin); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("with a key: %v", err)
	}
	if _, err := h.Accounts.SetRole(h.As(ada.Token), bob.User.ID, "owner"); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("unknown role: %v", err)
	}
}

func TestMembersInviteMembersWhenTheWorkspaceLetsThem(t *testing.T) {
	log := &audittest.Recorder{}
	h := newHarness(t, identity.WithAudit(log))
	ada := h.Admin()
	bob := h.As(h.Member().Token)
	if _, err := h.Invitations.Invite(bob, "carol@example.org", identity.RoleMember); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("member invites by default: %v", err)
	}
	if _, err := settings.New(h.Service, h.Store).UpdateWorkspace(h.As(ada.Token), settings.Change{Invitations: new(identity.WhoEveryone)}); err != nil {
		t.Fatal(err)
	}
	results, err := h.Invitations.Invites(bob, []invitations.InviteRequest{
		{Email: "carol@example.org", Role: identity.RoleMember},
		{Email: "dan@example.org", Role: identity.RoleAdmin},
	})
	if err != nil || results[0].Err != nil || !errors.Is(results[1].Err, identity.ErrForbidden) {
		t.Fatalf("member's invitations: %+v, %v", results, err)
	}
	if e := log.Last(t); e.Action != audit.InviteCreated || e.Target != "invites/"+results[0].Issued.Invite.ID.String() {
		t.Errorf("audit %+v", e)
	}
}

func TestBulkInvitationsAreBounded(t *testing.T) {
	h := newHarness(t)
	ada := h.As(h.Admin().Token)
	if _, err := h.Invitations.Invites(ada, nil); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("no rows: %v", err)
	}
	rows := make([]invitations.InviteRequest, invitations.MaxInvites+1)
	if _, err := h.Invitations.Invites(ada, rows); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("too many rows: %v", err)
	}
}

func TestOnlyAdminsInviteAnAddressThatHasAnAccount(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	asAda := h.As(ada.Token)
	bob := h.MailedMember(asAda, "bob@example.org", "Bob")
	carolInvite, err := h.Invitations.Bootstrap(context.Background(), "carol@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	carol, _ := h.Register(carolInvite.Link, "Carol")
	if _, err := h.Accounts.DisableUser(asAda, carol.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.New(h.Service, h.Store).UpdateWorkspace(asAda, settings.Change{Invitations: new(identity.WhoEveryone)}); err != nil {
		t.Fatal(err)
	}
	asBob := h.As(bob.Token)
	// An existing admin, an existing member, a disabled one: one answer.
	results, err := h.Invitations.Invites(asBob, []invitations.InviteRequest{
		{Email: ada.User.Email, Role: identity.RoleMember},
		{Email: bob.User.Email, Role: identity.RoleMember},
		{Email: carol.User.Email, Role: identity.RoleMember},
		{Email: "new@example.org", Role: identity.RoleMember},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results[:3] {
		if !errors.Is(r.Err, identity.ErrInvalidInput) || r.Err.Error() != results[0].Err.Error() {
			t.Errorf("%s: %v, want the same refusal as %v", r.Email, r.Err, results[0].Err)
		}
	}
	if results[3].Err != nil {
		t.Errorf("a new address: %v", results[3].Err)
	}
	if _, err := h.Invitations.Invite(asBob, bob.User.Email, identity.RoleMember); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("single invitation for an account: %v", err)
	}
	if _, err := h.Invitations.Invite(asAda, bob.User.Email, identity.RoleMember); err != nil {
		t.Errorf("an admin's recovery invitation: %v", err)
	}
}

func TestAFormerAdminChangesNoRole(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	grace := h.secondAdmin(h.As(ada.Token))
	h.storeRole(ada.User.ID, identity.RoleMember)
	// Ada's session still says admin; the locked admins say otherwise.
	stale := identity.WithPrincipal(context.Background(),
		identity.Principal{UserID: ada.User.ID, Role: identity.RoleAdmin, SessionID: uuid.New(), SignedInAt: h.Now})
	if _, err := h.Accounts.SetRole(stale, grace.User.ID, identity.RoleMember); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a former admin demoted the last one: %v", err)
	}
}

func TestAFormerAdminDisablesNoAdmin(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	grace := h.secondAdmin(h.As(ada.Token))
	// Grace demoted Ada a moment ago; Ada's session still says admin.
	h.storeRole(ada.User.ID, identity.RoleMember)
	stale := identity.WithPrincipal(context.Background(),
		identity.Principal{UserID: ada.User.ID, Role: identity.RoleAdmin, SessionID: uuid.New(), SignedInAt: h.Now})
	if _, err := h.Accounts.DisableUser(stale, grace.User.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a former admin disabled the last one: %v", err)
	}
	if u, err := h.Store.UserByID(context.Background(), grace.User.ID); err != nil || u.Disabled {
		t.Errorf("grace %+v, %v", u, err)
	}
	if _, err := h.Accounts.DisableUser(h.As(grace.Token), ada.User.ID); err != nil {
		t.Errorf("an admin disables a member: %v", err)
	}
}

// A guest may be made a member, which ends its term; a member is never
// made a guest, and keepsAnAdmin counts a guest as no admin.
func TestAGuestBecomesAMemberButNeverTheReverse(t *testing.T) {
	readable := identitytest.Readable{}
	h := newHarness(t, identity.WithChannels(readable))
	ada := h.Admin()
	bob := h.Member()
	channel := uuid.New()
	readable[channel] = []uuid.UUID{ada.User.ID}
	gus := h.Guest(ada.Token, 30, channel)
	if _, err := h.Accounts.SetRole(h.As(ada.Token), bob.User.ID, identity.RoleGuest); !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a member made a guest: %v", err)
	}
	u, err := h.Accounts.SetRole(h.As(ada.Token), gus.User.ID, identity.RoleMember)
	if err != nil || u.Role != identity.RoleMember {
		t.Fatalf("a guest made a member: %+v, %v", u, err)
	}
	if left, _ := h.Store.GuestsOf(t.Context(), []uuid.UUID{gus.User.ID}); len(left) != 0 {
		t.Errorf("the term outlived the membership: %+v", left)
	}
}

func TestWorkspaceAndKeyChangesReachOpenPages(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	bob := h.Member()
	if _, err := settings.New(h.Service, h.Store).UpdateWorkspace(h.As(ada.Token), settings.Change{Name: new("Acme")}); err != nil {
		t.Fatal(err)
	}
	if events := h.Store.Events(); !slices.Contains(events, identity.WorkspaceEvent()) {
		t.Errorf("nobody hears of the new name: %+v", events)
	}
	key, err := keys.New(h.Service, h.Store).CreateMyAPIKey(h.As(bob.Token), identity.NewAPIKey{Name: "ci", Scopes: []string{identity.ScopeIdentityRead}})
	if err != nil {
		t.Fatal(err)
	}
	if err := keys.New(h.Service, h.Store).RevokeMyAPIKey(h.As(bob.Token), key.Key.ID); err != nil {
		t.Fatal(err)
	}
	mine := 0
	for _, e := range h.Store.Events() {
		if e == identity.APIKeysEvent(bob.User.ID) {
			mine++
		}
		if e.Type == identity.APIKeysChanged && e.UserID != bob.User.ID {
			t.Errorf("someone else hears of bob's own keys: %+v", e)
		}
	}
	if mine != 2 {
		t.Errorf("bob's other devices heard %d of 2 key changes", mine)
	}
}

// Disabling a service account revokes its keys, and the admins, who list
// them, hear of it.
func TestDisablingAServiceAccountTellsTheAdminsOfItsKeys(t *testing.T) {
	h := newHarness(t)
	ada := h.Admin()
	bot, err := h.ServiceAccounts.CreateServiceAccount(h.As(ada.Token), externalagents.NewServiceAccount{DisplayName: "Deploy bot", Role: identity.RoleMember})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Accounts.DisableUser(h.As(ada.Token), bot.ID); err != nil {
		t.Fatal(err)
	}
	events := h.Store.Events()
	if !slices.Contains(events, identity.APIKeysEvent(bot.ID)) ||
		!slices.Contains(events, identity.Event{Type: identity.APIKeysChanged, Topic: identity.UserTopic(ada.User.ID), UserID: ada.User.ID}) {
		t.Errorf("events %+v", events)
	}
}

// meanwhile is a store on which another admin's change commits between
// what a caller reads and the caller's transaction.
type meanwhile struct {
	identity.Store
	change func()
}

func (m *meanwhile) InTx(ctx context.Context, fn func(context.Context, identity.Store) error) error {
	if change := m.change; change != nil {
		m.change = nil
		change()
	}
	return m.Store.InTx(ctx, fn)
}

// Made an admin after the change read them as a compliance account, Carla
// loses on the way to member what an admin holds: her invitations too,
// and the audit log names the role she had.
func TestARoleChangeEndsWhatTheRoleOfNowHeld(t *testing.T) {
	log := &audittest.Recorder{}
	h := newHarness(t, identity.WithAudit(log))
	ada := h.Admin()
	carlas, err := h.Invitations.Invite(h.As(ada.Token), "carla@example.org", identity.RoleCompliance)
	if err != nil {
		t.Fatal(err)
	}
	carla, _ := h.Register(carlas.Link, "Carla")
	var issued invitations.IssuedInvite
	store := &meanwhile{Store: h.Store, change: func() {
		if _, err := h.Accounts.SetRole(h.As(ada.Token), carla.User.ID, identity.RoleAdmin); err != nil {
			t.Error(err)
		}
		if issued, err = h.Invitations.Invite(h.As(carla.Token), "dan@example.org", identity.RoleMember); err != nil {
			t.Error(err)
		}
	}}
	got, err := accounts.New(h.Service, store).SetRole(h.As(ada.Token), carla.User.ID, identity.RoleMember)
	if err != nil || got.Role != identity.RoleMember {
		t.Fatalf("%s, %v", got.Role, err)
	}
	if invite, err := h.Store.InviteByID(t.Context(), issued.Invite.ID); err != nil || invite.RevokedAt == nil {
		t.Errorf("the former admin's invitation %+v (%v), want it revoked", invite, err)
	}
	if e := log.Last(t); e.Details["from"] != "admin" {
		t.Errorf("audited from %q, want admin", e.Details["from"])
	}
}

// A key disables members only: a member made an admin after the key's
// call read them stays.
func TestAKeyDisablesNobodyMadeAnAdminMeanwhile(t *testing.T) {
	h := newHarness(t)
	ada, bob := h.Admin(), h.Member()
	key, err := keys.New(h.Service, h.Store).CreateMyAPIKey(h.As(ada.Token), opsKey)
	if err != nil {
		t.Fatal(err)
	}
	asKey, err := h.AsKeyIn(key.Token, identity.ScopeIdentityWrite)
	if err != nil {
		t.Fatal(err)
	}
	store := &meanwhile{Store: h.Store, change: func() {
		if _, err := h.Accounts.SetRole(h.As(ada.Token), bob.User.ID, identity.RoleAdmin); err != nil {
			t.Error(err)
		}
	}}
	service := identityOn(t, h, store)
	if _, err := accounts.New(service, store).DisableUser(asKey, bob.User.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a key disabled an admin: %v, want ErrForbidden", err)
	}
	if u, _ := h.Store.UserByID(t.Context(), bob.User.ID); u.Disabled {
		t.Error("Bob is disabled")
	}
}

// identityOn is h's core on store.
func identityOn(t *testing.T, h *harness, store identity.Store) *identity.Service {
	t.Helper()
	service, err := identity.NewService(store, h.Ceremonies, &identitytest.Authenticator{}, identitytest.Settings(),
		identity.WithClock(func() time.Time { return h.Now }))
	if err != nil {
		t.Fatal(err)
	}
	return service
}
