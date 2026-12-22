// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

func TestAnImportedPersonIsMatchedByAddressOrGetsAnAccountWithoutAWayIn(t *testing.T) {
	h := newHarness(t)
	admin := h.Admin()
	ctx := context.Background()
	id, ours, err := h.records.ImportPerson(ctx, uuid.NewV7(), "ADMIN@example.org", "Someone Else", false)
	if err != nil || ours || id != admin.User.ID {
		t.Fatalf("the admin's address: %s %v %v", id, ours, err)
	}
	grace := uuid.NewV7()
	id, ours, err = h.records.ImportPerson(ctx, grace, "grace@example.org", "Grace Hopper", false)
	if err != nil || !ours || id != grace {
		t.Fatalf("a new person: %s %v %v", id, ours, err)
	}
	u, err := h.Store.UserByID(ctx, id)
	if err != nil || u.Kind != identity.KindPerson || u.Role != identity.RoleMember || u.Disabled || u.DisplayName != "Grace Hopper" {
		t.Errorf("the account: %+v, %v", u, err)
	}
	if keys, _ := h.Store.PasskeysOfUser(ctx, id); len(keys) != 0 {
		t.Errorf("passkeys: %v", keys)
	}
	// An import that stopped before it recorded her finds her as its own.
	if again, ours, err := h.records.ImportPerson(ctx, grace, "grace@example.org", "Grace", false); err != nil || !ours || again != grace {
		t.Errorf("the import again: %s %v %v", again, ours, err)
	}
	if other, ours, err := h.records.ImportPerson(ctx, uuid.NewV7(), "grace@example.org", "Grace", false); err != nil || ours || other != grace {
		t.Errorf("another import: %s %v %v", other, ours, err)
	}
	gone, _, err := h.records.ImportPerson(ctx, uuid.NewV7(), "left@example.org", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := h.Store.UserByID(ctx, gone); !u.Disabled || u.DisplayName != "left" {
		t.Errorf("one who left: %+v", u)
	}
	if _, _, err := h.records.ImportPerson(ctx, uuid.NewV7(), "not an address", "x", false); err == nil {
		t.Error("an invalid address was taken")
	}
}

func TestAConfirmedBotBecomesAServiceAccountOfTheAdminOnce(t *testing.T) {
	h := newHarness(t)
	admin := h.Admin()
	id := uuid.NewV7()
	for range 2 {
		if err := h.records.ImportBot(context.Background(), id, "Build bot", admin.User.ID); err != nil {
			t.Fatal(err)
		}
	}
	if all, _ := h.Store.ListUsers(context.Background()); len(all) != 2 {
		t.Errorf("accounts: %d, want the admin and the bot", len(all))
	}
	u, err := h.Store.UserByID(context.Background(), id)
	if err != nil || u.Kind != identity.KindService || u.CreatedBy == nil || *u.CreatedBy != admin.User.ID {
		t.Errorf("the bot: %+v, %v", u, err)
	}
}

// A skipped person is a removed account, made once, and the targets an
// admin maps people to are members and admins, never a service account or
// a guest (docs/explanation/guests.md).
func TestASkippedPersonIsARemovedAccountAndOnlyInsidersAreTargets(t *testing.T) {
	readable := identitytest.Readable{}
	h := newHarness(t, identity.WithChannels(readable))
	admin := h.Admin()
	channel := uuid.NewV7()
	readable[channel] = []uuid.UUID{admin.User.ID}
	ctx := context.Background()
	skipped := uuid.NewV7()
	for range 2 {
		if err := h.records.ImportRemoved(ctx, skipped); err != nil {
			t.Fatal(err)
		}
	}
	if removed, err := h.records.RemovedAccounts(h.As(admin.Token)); err != nil || !slices.Contains(removed, skipped) {
		t.Errorf("removed %v, %v", removed, err)
	}
	if err := h.records.ImportRemoved(ctx, admin.User.ID); err != nil {
		t.Fatal(err)
	}
	bot := uuid.NewV7()
	if err := h.records.ImportBot(ctx, bot, "Build bot", admin.User.ID); err != nil {
		t.Fatal(err)
	}
	guest := h.Guest(admin.Token, 30, channel).User.ID
	targets, err := h.records.ImportTargets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(targets, func(u identity.User) bool { return u.ID == admin.User.ID }) ||
		slices.ContainsFunc(targets, func(u identity.User) bool { return u.ID == bot || u.ID == skipped || u.ID == guest }) {
		t.Errorf("targets %+v", targets)
	}
	of, err := h.records.ImportTargetsOf(ctx, []uuid.UUID{admin.User.ID, bot, skipped, guest})
	if err != nil || len(of) != 1 || of[0].ID != admin.User.ID {
		t.Errorf("targets of the ids %+v, %v", of, err)
	}
	// A legal hold reads every account it names.
	people, err := h.records.AccountsOf(ctx, []uuid.UUID{admin.User.ID, bot, guest, uuid.NewV7()})
	if err != nil || len(people) != 3 {
		t.Errorf("people of the ids %+v, %v", people, err)
	}
}

// An imported account is unclaimed until its person has a way in: then
// an import no longer brings their settings.
func TestAnImportedAccountIsUnclaimedUntilItHasAWayIn(t *testing.T) {
	h := newHarness(t)
	admin := h.Admin()
	ctx := t.Context()
	grace := uuid.NewV7()
	if _, _, err := h.records.ImportPerson(ctx, grace, "grace@example.org", "Grace", false); err != nil {
		t.Fatal(err)
	}
	if ok, err := h.records.ImportUnclaimed(ctx, grace); err != nil || !ok {
		t.Errorf("a new imported account: %v %v", ok, err)
	}
	if ok, err := h.records.ImportUnclaimed(ctx, admin.User.ID); err != nil || ok {
		t.Errorf("an account in use: %v %v", ok, err)
	}
	if err := h.Store.InsertSignOnLink(ctx, identity.SignOnLink{ID: uuid.NewV7(), UserID: grace, ProviderID: uuid.NewV7(), Subject: "grace"}); err != nil {
		t.Fatal(err)
	}
	if ok, err := h.records.ImportUnclaimed(ctx, grace); err != nil || ok {
		t.Errorf("a claimed imported account: %v %v", ok, err)
	}
}

// An imported name is cleaned, never refused, so the import goes on;
// without anything visible the address names the account.
func TestAnImportedNameWithHiddenCharactersIsCleaned(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	for email, raw := range map[string]string{"grace@example.org": "Grace\u202e Hopper\u200b", "alan@example.org": "\u3164"} {
		id, _, err := h.records.ImportPerson(ctx, uuid.NewV7(), email, raw, false)
		if err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		if u, _ := h.Store.UserByID(ctx, id); u.DisplayName != map[string]string{"grace@example.org": "Grace Hopper", "alan@example.org": "alan"}[email] {
			t.Errorf("%q: named %q", raw, u.DisplayName)
		}
	}
	bot := uuid.NewV7()
	if err := h.records.ImportBot(ctx, bot, "\u200b", h.Admin().User.ID); err != nil {
		t.Fatal(err)
	}
	if u, _ := h.Store.UserByID(ctx, bot); u.DisplayName != "Bot" {
		t.Errorf("bot named %q", u.DisplayName)
	}
}
