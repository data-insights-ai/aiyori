// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity_test

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

func TestDisablingAnAccountTakesEveryAccessAway(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	invite, _ := h.invitations.Invite(h.as(admin.Token), "bob@example.org", identity.RoleMember)
	bob, credentialID := h.register(invite.Link, "Bob")
	key, _ := h.keys.CreateMyAPIKey(h.as(bob.Token), identity.NewAPIKey{Name: "k", Scopes: []string{identity.ScopeIdentityRead}})

	disabled, err := h.accounts.DisableUser(h.as(admin.Token), bob.User.ID)
	if err != nil || !disabled.Disabled {
		t.Fatalf("disable: %+v, %v", disabled, err)
	}
	if _, err := h.service.Authenticate(context.Background(), bob.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("session after disable: %v", err)
	}
	if _, err := h.asKey(key.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("key after disable: %v", err)
	}
	if _, err := h.login(credentialID, bob.User.Handle); !errors.Is(err, identity.ErrCeremonyFailed) {
		t.Errorf("passkey after disable: %v", err)
	}

	if _, err := h.accounts.EnableUser(h.as(admin.Token), bob.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.login(credentialID, bob.User.Handle); err != nil {
		t.Errorf("passkey after enable: %v", err)
	}
	if _, err := h.asKey(key.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("the old key came back with enable: %v", err)
	}
}

func TestAnAdminCannotDisableThemselves(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	if _, err := h.accounts.DisableUser(h.as(admin.Token), admin.User.ID); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("self-disable: %v, want ErrInvalidInput", err)
	}
}

func TestAnAdminKeyCanTakeAccessAwayButNotGiveIt(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	bob := h.member()
	key, err := h.keys.CreateMyAPIKey(h.as(admin.Token), identity.NewAPIKey{Name: "ops", Scopes: []string{identity.ScopeIdentityAdminWrite}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, _ := h.asKeyIn(key.Token, identity.ScopeIdentityWrite)
	if _, err := h.accounts.DisableUser(ctx, bob.User.ID); err != nil {
		t.Errorf("disable with an admin key: %v", err)
	}
	if _, err := h.accounts.EnableUser(ctx, bob.User.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("enable with an admin key: %v, want ErrForbidden", err)
	}
	if _, err := h.invitations.Invite(ctx, "eve@example.org", identity.RoleAdmin); !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("invite with an admin key: %v, want ErrForbidden", err)
	}
}

func TestAnAdminKeyCannotDisableAdmins(t *testing.T) {
	h := newHarness(t)
	ada := h.admin()
	invite, _ := h.invitations.Invite(h.as(ada.Token), "grace@example.org", identity.RoleAdmin)
	grace, _ := h.register(invite.Link, "Grace")
	bot, _ := h.serviceAccounts.CreateServiceAccount(h.as(ada.Token), serviceaccounts.NewServiceAccount{DisplayName: "Ops bot", Role: identity.RoleAdmin})
	key, _ := h.serviceAccounts.CreateServiceAccountKey(h.as(ada.Token), bot.ID, identity.NewAPIKey{Name: "k", Scopes: []string{identity.ScopeIdentityAdminWrite}})
	asBot, _ := h.asKeyIn(key.Token, identity.ScopeIdentityWrite)

	for _, admin := range []identity.SignedIn{ada, grace} {
		if _, err := h.accounts.DisableUser(asBot, admin.User.ID); !errors.Is(err, identity.ErrForbidden) {
			t.Errorf("an admin key disables %s: %v, want ErrForbidden", admin.User.DisplayName, err)
		}
	}
	if _, err := h.accounts.DisableUser(h.as(ada.Token), grace.User.ID); err != nil {
		t.Errorf("an admin disables another admin in a session: %v", err)
	}
}

func TestADisabledAccountCannotBeInvitedBackIn(t *testing.T) {
	h := newHarness(t)
	ada := h.admin()
	mailed := []invitations.InviteRequest{{Email: "bob@example.org", Role: identity.RoleMember, Mail: true}}
	if _, err := h.invitations.Invites(h.as(ada.Token), mailed); err != nil {
		t.Fatal(err)
	}
	h.register(h.mail.InvitationLink("bob@example.org"), "Bob")
	_, err := h.invitations.Invite(h.as(ada.Token), "bob@example.org", identity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	bob, _ := h.store.UserByEmail(context.Background(), "bob@example.org")
	againLink := h.mail.RecoveryLink(bob.ID)
	if _, err := h.accounts.DisableUser(h.as(ada.Token), bob.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.invitations.Invite(h.as(ada.Token), "bob@example.org", identity.RoleMember); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("invite a disabled account: %v, want ErrInvalidInput", err)
	}
	if _, err := h.accounts.BeginRegistration(context.Background(), tokenOf(t, againLink), "", "Laptop"); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("an invitation issued before the disable: %v, want ErrInviteInvalid", err)
	}
}

func TestAnAccountDisabledDuringRegistrationGetsNoPasskey(t *testing.T) {
	h := newHarness(t)
	ada := h.admin()
	mailed := []invitations.InviteRequest{{Email: "bob@example.org", Role: identity.RoleMember, Mail: true}}
	if _, err := h.invitations.Invites(h.as(ada.Token), mailed); err != nil {
		t.Fatal(err)
	}
	h.register(h.mail.InvitationLink("bob@example.org"), "Bob")
	if _, err := h.invitations.Invite(h.as(ada.Token), "bob@example.org", identity.RoleMember); err != nil {
		t.Fatal(err)
	}
	bob, _ := h.store.UserByEmail(context.Background(), "bob@example.org")
	start, err := h.accounts.BeginRegistration(context.Background(), tokenOf(t, h.mail.RecoveryLink(bob.ID)), "", "Phone")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.accounts.DisableUser(h.as(ada.Token), bob.ID); err != nil {
		t.Fatal(err)
	}
	answer := identitytest.Answer{Challenge: identitytest.Challenge(start.Options), CredentialID: []byte{9}, Handle: identitytest.Handle(start.Options)}
	if _, err := h.accounts.FinishRegistration(context.Background(), start.CeremonyID, answer.Encode(), ""); !errors.Is(err, identity.ErrInviteInvalid) {
		t.Errorf("finish for a disabled account: %v, want ErrInviteInvalid", err)
	}
	if passkeys, _ := h.store.PasskeysOfUser(context.Background(), bob.ID); len(passkeys) != 1 {
		t.Errorf("%d passkeys, want only the first", len(passkeys))
	}
}

func TestDisablingTellsWhatLivesOutsideTheStore(t *testing.T) {
	var ended []uuid.UUID
	h := newHarness(t, identity.WithAccessEnded(func(_ context.Context, id uuid.UUID) { ended = append(ended, id) }))
	ada := h.admin()
	bob := h.member()
	if _, err := h.accounts.DisableUser(h.as(bob.Token), ada.User.ID); err == nil {
		t.Fatal("a member disabled an admin")
	}
	if _, err := h.accounts.DisableUser(h.as(ada.Token), bob.User.ID); err != nil {
		t.Fatal(err)
	}
	if len(ended) != 1 || ended[0] != bob.User.ID {
		t.Errorf("access ended for %v, want only bob", ended)
	}
}

func TestActiveOfKeepsTheEnabledAccountsInOrder(t *testing.T) {
	h := newHarness(t)
	ada := h.admin()
	invite, _ := h.invitations.Invite(h.as(ada.Token), "grace@example.org", identity.RoleMember)
	grace, _ := h.register(invite.Link, "Grace Hopper")
	invite, _ = h.invitations.Invite(h.as(ada.Token), "bob@example.org", identity.RoleMember)
	bob, _ := h.register(invite.Link, "Bob")
	if _, err := h.accounts.DisableUser(h.as(ada.Token), bob.User.ID); err != nil {
		t.Fatal(err)
	}
	unknown := uuid.NewV7()
	got, err := h.service.ActiveOf(t.Context(), []uuid.UUID{grace.User.ID, bob.User.ID, unknown, ada.User.ID, grace.User.ID})
	if err != nil || len(got) != 2 || got[0] != grace.User.ID || got[1] != ada.User.ID {
		t.Errorf("ActiveOf = %v, %v", got, err)
	}
	if err := h.service.Active(t.Context(), []uuid.UUID{grace.User.ID, bob.User.ID}); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("a disabled account passed Active: %v", err)
	}
	if err := h.service.Active(t.Context(), []uuid.UUID{grace.User.ID, ada.User.ID, grace.User.ID}); err != nil {
		t.Errorf("enabled accounts failed Active: %v", err)
	}
}

// RolesOf gives the role of each enabled account, none of a disabled or
// unknown one.
func TestRolesOfGivesEnabledAccountsRoles(t *testing.T) {
	h := newHarness(t)
	ada := h.admin()
	invite, _ := h.invitations.Invite(h.as(ada.Token), "grace@example.org", identity.RoleMember)
	grace, _ := h.register(invite.Link, "Grace Hopper")
	invite, _ = h.invitations.Invite(h.as(ada.Token), "bob@example.org", identity.RoleMember)
	bob, _ := h.register(invite.Link, "Bob")
	if _, err := h.accounts.DisableUser(h.as(ada.Token), bob.User.ID); err != nil {
		t.Fatal(err)
	}
	got, err := h.service.RolesOf(t.Context(), []uuid.UUID{grace.User.ID, bob.User.ID, uuid.NewV7(), ada.User.ID})
	want := map[uuid.UUID]identity.Role{grace.User.ID: identity.RoleMember, ada.User.ID: identity.RoleAdmin}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("RolesOf = %v, %v; want %v", got, err, want)
	}
}

// PeopleOf leaves out what is no person, an assistant among them, and
// disabled people.
func TestPeopleOfKeepsEnabledPeopleOnly(t *testing.T) {
	h := newHarness(t)
	ada := h.admin()
	invite, _ := h.invitations.Invite(h.as(ada.Token), "bob@example.org", identity.RoleMember)
	bob, _ := h.register(invite.Link, "Bob")
	if _, err := h.accounts.DisableUser(h.as(ada.Token), bob.User.ID); err != nil {
		t.Fatal(err)
	}
	helper, err := h.serviceAccounts.CreateAssistantAccount(h.as(ada.Token), serviceaccounts.NewAssistantAccount{
		ID: uuid.NewV7(), DisplayName: "Helper", CreatedBy: ada.User.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.service.PeopleOf(t.Context(), []uuid.UUID{helper.ID, bob.User.ID, ada.User.ID, ada.User.ID})
	if err != nil || len(got) != 1 || got[0] != ada.User.ID {
		t.Errorf("PeopleOf = %v, %v; want ada alone", got, err)
	}
	if active, _ := h.service.ActiveOf(t.Context(), []uuid.UUID{helper.ID}); len(active) != 1 {
		t.Errorf("ActiveOf left out the enabled assistant: %v", active)
	}
}

// A name shows wherever its account does, so one that hides characters or
// turns the text around it is refused, as a title is.
func TestANameIsOneLineWithoutHiddenOrDirectionCharacters(t *testing.T) {
	for raw, ok := range map[string]bool{
		// What writing needs: accents, combining marks, Arabic and Persian
		// with its non-joiner, an Indic virama with a joiner, emoji with
		// their selectors, joiners, skin tones, flags and keycaps.
		"  Zoë Ångström ": true, "Zoe\u0308": true, "محمد": true, "می\u200cخواهم": true, "क्\u200dष": true,
		"Ada 👨\u200d💻": true, "Ada ❤\ufe0f": true, "👩\u200d❤\ufe0f\u200d👨": true, "👍🏽": true,
		"🇦🇹": true, "1\ufe0f\u20e3": true, "Ada 👩🏽\u200d💻": true,
		// Joiners out of place.
		"\u200dAda": false, "Ada\u200d": false, "Ada\u200d\u200dB": false, "Ada \u200cB": false, "Ada\u200c\u202eB": false,
		"a\u200d\ufe0f": false, "❤\ufe0e\u200d👨": false, "❤\ufe0f\u200d\ufe0f": false,
		// Selectors out of place: alone, doubled, after a mark or a space.
		"\ufe0fAda": false, "Ada ❤\ufe0f\ufe0f": false, "e\u0301\ufe0f": false, "Ada \ufe0f": false, "Ada\U000E0100\U000E0101": false,
		// Hidden and direction characters, separators and fillers.
		"Ada\ufeffB": false, "Ada\u2060B": false, "Ada\U000E0041": false, "Ada\u202eLovelace": false, "Ada\u200b": false,
		"\u2066Ada": false, "Ada\u200eB": false, "Ada\nB": false, "Ada\tB": false, "Ada\u2028B": false, "Ada\u2029B": false,
		"Ada\u3164": false, "\u115fAda": false, "Ada\uffa0B": false, "\u2800": false, "\u0301\u0302": false, "  ": false,
		// The tag flags of England, Scotland and Wales use tag characters.
		"🏴\U000E0067\U000E0062\U000E0065\U000E006E\U000E0067\U000E007F": false,
		"Ada\xff": false,
		// Default-ignorable, private-use, unassigned and noncharacters.
		"Ada\u034fB": false, "Ada\u17b4B": false, "Ada\u17b5B": false, "Ada\u2065B": false,
		"Ada\U000E0080": false, "Ada\U000E01F0": false, "Ada\ue000": false, "Ada\U000F0000": false,
		"Ada\uffff": false, "Ada\ufdd0": false, "Ada\U0001FFFE": false, "Ada\U0002FFFF": false,
		"Ada\u0378": false, "Ada\U000E0FFF": false,
		// Mongolian's variation selectors are selectors: one after a letter.
		"ᠠ\u180b": true, "ᠠ\u180f": true, "ᠠ\u180b\u180c": false, "\u180dᠠ": false,
	} {
		if _, err := identity.NormalizeName("displayName", raw); (err == nil) != ok || err != nil && !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%+q: %v", raw, err)
		}
	}
}

// What a provider or an import sends is made a name NormalizeName takes.
func TestCleanNameDropsWhatANameMayNotHave(t *testing.T) {
	for raw, want := range map[string]string{
		"Dana\u202e Doe\u200b": "Dana Doe", "Ada\nLovelace": "Ada Lovelace", "\u200dAda\u200d\u200d": "Ada",
		"❤\ufe0f\ufe0f": "❤\ufe0f", "می\u200cخواهم": "می\u200cخواهم", "\u3164\u200b": "fallback", "Ada\xff": "Ada",
		"a\u200b\u200db": "ab", "Ada\u034f\ue000\uffff": "Ada",
		// Dropped characters never take the place of visible ones.
		strings.Repeat("\U000E0041", 100) + "Dana":              "Dana",
		strings.Repeat("\u200b", 99) + strings.Repeat("x", 101): strings.Repeat("x", 100),
	} {
		if got, err := identity.CleanName(raw, "fallback"); err != nil || got != want {
			t.Errorf("%+q: %+q, %v", raw, got, err)
		}
	}
	if _, err := identity.CleanName("\u200b", "\u3164"); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("nothing visible at all: %v", err)
	}
}

// stuck fails to describe any account.
type stuck struct{}

func (stuck) DescribeServices(context.Context, []uuid.UUID) (map[uuid.UUID]identity.Described, error) {
	return nil, errors.New("down")
}

// An assistant is a hosted agent, a service account what the invocations
// module describes and an external agent without it or where it says
// nothing, a person a person; a description that fails fails the read.
func TestWhatAnAccountIsIsDescribedByKind(t *testing.T) {
	h := newHarness(t)
	person, assistant, service, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	users := []identity.User{
		{ID: person, Kind: identity.KindPerson}, {ID: assistant, Kind: identity.KindAssistant},
		{ID: service, Kind: identity.KindService}, {ID: other, Kind: identity.KindService},
	}
	without, err := h.service.Describe(t.Context(), users)
	if err != nil {
		t.Fatal(err)
	}
	external := identity.Described{Party: identity.PartyAgent, Runtime: identity.RuntimeExternal}
	want := map[uuid.UUID]identity.Described{
		person: {Party: identity.PartyPerson}, assistant: {Party: identity.PartyAgent, Runtime: identity.RuntimeHosted},
		service: external, other: external,
	}
	if !maps.Equal(without, want) {
		t.Errorf("without the module %v", without)
	}
	h.service.SetRuntimes(describedAs{service: {Party: identity.PartyWorkflow}})
	with, err := h.service.Describe(t.Context(), users)
	if err != nil {
		t.Fatal(err)
	}
	want[service] = identity.Described{Party: identity.PartyWorkflow}
	if !maps.Equal(with, want) {
		t.Errorf("with the module %v", with)
	}
	h.service.SetRuntimes(stuck{})
	_, err = h.service.Describe(t.Context(), users)
	if err == nil {
		t.Error("a failed description shows a default")
	}
}

// describedAs describes what it names.
type describedAs map[uuid.UUID]identity.Described

func (r describedAs) DescribeServices(context.Context, []uuid.UUID) (map[uuid.UUID]identity.Described, error) {
	return r, nil
}
