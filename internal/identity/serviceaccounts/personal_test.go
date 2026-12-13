// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package serviceaccounts_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
)

// A person creates a service account of their own for an AI tool: owned
// by them, a member, audited with its owner; never the workspace's, an
// admin's role or a guest's.
func TestAPersonCreatesTheirOwnServiceAccount(t *testing.T) {
	log := &audittest.Recorder{}
	readable := identitytest.Readable{}
	h := newHarness(t, identity.WithAudit(log), identity.WithChannels(readable))
	admin := h.Admin()
	ada := h.As(h.Member().Token)
	adaID := must(h.Service.Me(ada))(t).ID

	bot, err := h.accounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: "Grok"})
	if err != nil {
		t.Fatal(err)
	}
	if bot.Kind != identity.KindService || bot.Role != identity.RoleMember || bot.OwnerID == nil || *bot.OwnerID != adaID {
		t.Errorf("the account %+v", bot)
	}
	e := log.Last(t)
	if e.Action != audit.ServiceAccountCreated || e.Details["owner"] != adaID.String() {
		t.Errorf("audited %+v", e)
	}
	_, err = h.accounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: "Ops", Personal: new(false)})
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a member creates the workspace's: %v", err)
	}
	_, err = h.accounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: "Root", Role: identity.RoleAdmin})
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("a personal admin: %v", err)
	}
	channel := uuid.NewV7()
	readable[channel] = []uuid.UUID{admin.User.ID}
	guest := h.As(h.Guest(admin.Token, 30, channel).Token)
	_, err = h.accounts.CreateServiceAccount(guest, serviceaccounts.NewServiceAccount{DisplayName: "Guest bot"})
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a guest's: %v", err)
	}

	asAdmin := h.As(admin.Token)
	ops, err := h.accounts.CreateServiceAccount(asAdmin, serviceaccounts.NewServiceAccount{DisplayName: "Ops"})
	if err != nil || ops.OwnerID != nil {
		t.Errorf("an admin's is the workspace's: %+v, %v", ops, err)
	}
	mine, err := h.accounts.CreateServiceAccount(asAdmin, serviceaccounts.NewServiceAccount{DisplayName: "Claude", Personal: new(true)})
	if err != nil || mine.OwnerID == nil || *mine.OwnerID != admin.User.ID {
		t.Errorf("an admin's own: %+v, %v", mine, err)
	}

	listed, err := h.accounts.MyServiceAccounts(ada)
	if err != nil || len(listed) != 1 || listed[0].ID != bot.ID {
		t.Errorf("ada's accounts %+v, %v", listed, err)
	}
}

// The workspace decides whether people create their own; admins always
// may. Once it says admins, an owner issues no new key either.
func TestTheWorkspaceDecidesWhoCreatesServiceAccounts(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	ada := h.As(h.Member().Token)
	bot := must(h.accounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: "Grok"}))(t)
	if err := h.accounts.MayUseOwn(ada, bot.ID); err != nil {
		t.Errorf("the owner uses their own: %v", err)
	}

	_, err := settings.New(h.Service, h.Store).UpdateWorkspace(admin, settings.Change{ServiceAccountCreation: new(identity.WhoAdmins)})
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.accounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: "Gemini"})
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("created while only admins may: %v", err)
	}
	key := identity.NewAPIKey{Name: "grok", Scopes: []string{identity.ScopeIdentityRead}}
	_, err = h.accounts.CreateServiceAccountKey(ada, bot.ID, key)
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("a key while only admins may: %v", err)
	}
	err = h.accounts.MayChangeWebhook(ada, bot.ID)
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("its webhook changed while only admins may: %v", err)
	}
	err = h.accounts.MayUseOwn(ada, bot.ID)
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("used while only admins may: %v", err)
	}
	_, err = h.accounts.CreateServiceAccount(admin, serviceaccounts.NewServiceAccount{DisplayName: "Claude", Personal: new(true)})
	if err != nil {
		t.Errorf("an admin's own: %v", err)
	}
}

// A person has at most MaxPersonal enabled service accounts; disabling one
// makes room.
func TestAPersonOwnsAFewServiceAccounts(t *testing.T) {
	h := newHarness(t)
	ada := h.As(h.Member().Token)
	var first identity.User
	for i := range serviceaccounts.MaxPersonal {
		u := must(h.accounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: fmt.Sprintf("Bot %d", i)}))(t)
		if i == 0 {
			first = u
		}
	}
	_, err := h.accounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: "One more"})
	if !errors.Is(err, serviceaccounts.ErrTooManyPersonal) || !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("one beyond the limit: %v", err)
	}
	_, err = h.accounts.DisableMyServiceAccount(ada, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.accounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: "One more"})
	if err != nil {
		t.Errorf("after disabling one: %v", err)
	}
}

// Disabling makes room among the enabled, but not without end: an owner
// cannot enable one again, so creating and disabling stops at MaxOwned.
func TestCreatingAndDisablingStopsAtTheTotal(t *testing.T) {
	h := newHarness(t)
	ada := h.As(h.Member().Token)
	for i := range serviceaccounts.MaxOwned {
		u, err := h.accounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: fmt.Sprintf("Bot %d", i)})
		if err != nil {
			t.Fatalf("account %d: %v", i, err)
		}
		_, err = h.accounts.DisableMyServiceAccount(ada, u.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := h.accounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: "One more"})
	if !errors.Is(err, serviceaccounts.ErrTooManyOwned) || !errors.Is(err, identity.ErrConflict) {
		t.Errorf("one beyond the total: %v", err)
	}
}

// Only its owner issues a key for a person's account, so it never acts for
// anyone but its owner's tool; an admin lists and revokes its keys. The
// key never may more than a member.
func TestOnlyTheOwnerIssuesAPersonalAccountsKey(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	ada := h.As(h.Member().Token)
	bob := h.As(h.MailedMember(admin, "carol@example.org", "Carol").Token)
	bot := must(h.accounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: "Grok"}))(t)
	key := identity.NewAPIKey{Name: "grok", Scopes: []string{identity.ScopeIdentityRead}}

	_, err := h.accounts.CreateServiceAccountKey(admin, bot.ID, key)
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("an admin's key for ada's account: %v", err)
	}
	_, err = h.accounts.CreateServiceAccountKey(bob, bot.ID, key)
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("bob's key for ada's account: %v", err)
	}
	_, err = h.accounts.ServiceAccountKeys(bob, bot.ID)
	if !errors.Is(err, identity.ErrForbidden) {
		t.Errorf("bob lists its keys: %v", err)
	}
	admins := identity.NewAPIKey{Name: "x", Scopes: []string{identity.ScopeIdentityAdminRead}}
	_, err = h.accounts.CreateServiceAccountKey(ada, bot.ID, admins)
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("an admin scope: %v", err)
	}
	issued, err := h.accounts.CreateServiceAccountKey(ada, bot.ID, key)
	if err != nil {
		t.Fatal(err)
	}
	as, err := h.AsKey(issued.Token)
	if err != nil {
		t.Fatal(err)
	}
	me := must(h.Service.Me(as))(t)
	if me.ID != bot.ID {
		t.Errorf("the key acts as %v, want the account", me.ID)
	}
	keys, err := h.accounts.ServiceAccountKeys(admin, bot.ID)
	if err != nil || len(keys) != 1 {
		t.Errorf("the admin lists %v, %v", keys, err)
	}
	err = h.accounts.RevokeServiceAccountKey(admin, bot.ID, issued.Key.ID)
	if err != nil {
		t.Errorf("the admin revokes: %v", err)
	}
}

// Its owner disables an account of theirs, which ends its keys; nobody
// else does so here, and a disabled one takes no key.
func TestAnOwnerDisablesTheirServiceAccount(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	ada := h.As(h.Member().Token)
	bob := h.As(h.MailedMember(admin, "carol@example.org", "Carol").Token)
	bot := must(h.accounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: "Grok"}))(t)
	issued := must(h.accounts.CreateServiceAccountKey(ada, bot.ID, identity.NewAPIKey{Name: "grok", Scopes: []string{identity.ScopeIdentityRead}}))(t)

	_, err := h.accounts.DisableMyServiceAccount(bob, bot.ID)
	if !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("bob disables ada's: %v", err)
	}
	_, err = h.accounts.DisableMyServiceAccount(ada, uuid.NewV7())
	if !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("an unknown account: %v", err)
	}
	u, err := h.accounts.DisableMyServiceAccount(ada, bot.ID)
	if err != nil || !u.Disabled {
		t.Fatalf("disabled %+v, %v", u, err)
	}
	_, err = h.AsKey(issued.Token)
	if !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("its key after: %v", err)
	}
	again := identity.NewAPIKey{Name: "again", Scopes: []string{identity.ScopeIdentityRead}}
	_, err = h.accounts.CreateServiceAccountKey(ada, bot.ID, again)
	if !errors.Is(err, identity.ErrConflict) {
		t.Errorf("a key for the disabled account: %v", err)
	}
}

// A person's service account ends with them: disabling the owner disables
// it and ends its key.
func TestAPersonalAccountEndsWithItsOwner(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	member := h.Member()
	ada := h.As(member.Token)
	bot := must(h.accounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: "Grok"}))(t)
	issued := must(h.accounts.CreateServiceAccountKey(ada, bot.ID, identity.NewAPIKey{Name: "grok", Scopes: []string{identity.ScopeIdentityRead}}))(t)

	_, err := h.Accounts.DisableUser(admin, member.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := must(h.Store.UserByID(t.Context(), bot.ID))(t)
	if !got.Disabled {
		t.Error("the owner's account stays enabled")
	}
	_, err = h.AsKey(issued.Token)
	if !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("its key after: %v", err)
	}
}

// Anyone opens a direct conversation with a person's service account;
// only its owner adds it to a channel, an admin neither.
func TestAnyoneWritesToAPersonalAccountOnlyItsOwnerAddsIt(t *testing.T) {
	owner, other := uuid.NewV7(), uuid.NewV7()
	bot := identity.User{ID: uuid.NewV7(), Kind: identity.KindService, OwnerID: &owner}
	assistant := identity.User{ID: uuid.NewV7(), Kind: identity.KindAssistant, OwnerID: &owner}
	for _, c := range []struct {
		name           string
		p              identity.Principal
		u              identity.User
		add, directMsg bool
	}{
		{"the owner, their bot", identity.Principal{UserID: owner, Role: identity.RoleMember}, bot, true, true},
		{"another person, the bot", identity.Principal{UserID: other, Role: identity.RoleMember}, bot, false, true},
		{"an admin, the bot", identity.Principal{UserID: other, Role: identity.RoleAdmin}, bot, false, true},
		{"another person, the assistant", identity.Principal{UserID: other, Role: identity.RoleMember}, assistant, false, false},
		{"an admin, the assistant", identity.Principal{UserID: other, Role: identity.RoleAdmin}, assistant, true, true},
	} {
		got := identity.AddableBy(c.p, c.u)
		if got != c.add {
			t.Errorf("%s: addable %v", c.name, got)
		}
		got = identity.DirectableBy(c.p, c.u)
		if got != c.directMsg {
			t.Errorf("%s: directable %v", c.name, got)
		}
	}
}

func TestTheDirectoryOffersAPersonalAccountToWriteToNotToAdd(t *testing.T) {
	h := newHarness(t)
	admin := h.As(h.Admin().Token)
	ada := h.As(h.Member().Token)
	bot := must(h.accounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: "Grok"}))(t)
	for _, c := range []struct {
		name       string
		as         context.Context
		addable    bool
		directable bool
	}{{"its owner", ada, true, true}, {"an admin", admin, false, true}} {
		directory, err := h.People.Directory(c.as)
		if err != nil {
			t.Fatal(err)
		}
		e, ok := entry(directory, bot.ID)
		if !ok || e.Addable != c.addable || e.Directable != c.directable {
			t.Errorf("%s sees %+v", c.name, e)
		}
	}
}

func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// Creating one of a person's own locks their account before it counts
// what they own, so creations at the same moment cannot pass the limits
// together.
func TestCreatingOnesOwnLocksTheOwnerFirst(t *testing.T) {
	h := newHarness(t)
	ada := h.As(h.Member().Token)
	var locks []string
	h.Store.TraceLocks(func(call string) { locks = append(locks, call) })
	_, err := h.accounts.CreateServiceAccount(ada, serviceaccounts.NewServiceAccount{DisplayName: "Bot"})
	if err != nil || !slices.Equal(locks, []string{"LockUser"}) {
		t.Errorf("locks: %v, %v", locks, err)
	}
}
