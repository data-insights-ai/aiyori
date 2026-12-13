// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package serviceaccounts_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

func TestAnAssistantAccountIsInTheDirectoryWithItsInitials(t *testing.T) {
	h := newHarness(t)
	admin := h.Admin()
	ctx := h.As(admin.Token)
	created, err := h.accounts.CreateAssistantAccount(ctx, serviceaccounts.NewAssistantAccount{
		ID: uuid.NewV7(), DisplayName: "  release helper ", CreatedBy: admin.User.ID,
	})
	if err != nil || created.Kind != identity.KindAssistant || created.Initials != "RH" || created.DisplayName != "release helper" ||
		created.Role != identity.RoleMember || created.OwnerID != nil {
		t.Fatalf("created %+v, %v", created, err)
	}
	directory, _ := h.People.Directory(ctx)
	if e, _ := entry(directory, created.ID); e.Kind != identity.KindAssistant || e.Initials != "RH" || !e.Addable {
		t.Errorf("directory %+v", directory)
	}
	kinds, err := h.Service.Kinds(ctx, []uuid.UUID{created.ID, admin.User.ID, uuid.NewV7()})
	if err != nil || len(kinds) != 2 || kinds[created.ID] != identity.KindAssistant || kinds[admin.User.ID] != identity.KindPerson {
		t.Errorf("kinds %v, %v", kinds, err)
	}
	if _, err := h.accounts.AssistantAccount(ctx, admin.User.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("a person as assistant: %v", err)
	}
}

func TestAssistantInitialsAreOneOrTwoLettersOrDigits(t *testing.T) {
	h := newHarness(t)
	admin := h.Admin()
	ctx := h.As(admin.Token)
	a, err := h.accounts.CreateAssistantAccount(ctx, serviceaccounts.NewAssistantAccount{
		ID: uuid.NewV7(), DisplayName: "Ünal", Initials: "ü", CreatedBy: admin.User.ID,
	})
	if err != nil || a.Initials != "Ü" {
		t.Fatalf("created %+v, %v", a, err)
	}
	for _, initials := range []string{"ABC", "A!", "--"} {
		_, err := h.accounts.UpdateAssistantAccount(ctx, a.ID, serviceaccounts.AssistantProfile{DisplayName: "x", Initials: initials})
		if !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("initials %q: %v", initials, err)
		}
	}
	if _, err := h.accounts.UpdateAssistantAccount(ctx, a.ID, serviceaccounts.AssistantProfile{DisplayName: "!!!"}); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("a name without letters gives no initials: %v", err)
	}
	changed, err := h.accounts.UpdateAssistantAccount(ctx, a.ID, serviceaccounts.AssistantProfile{DisplayName: "Support", Initials: "s2"})
	if err != nil || changed.DisplayName != "Support" || changed.Initials != "S2" {
		t.Errorf("changed %+v, %v", changed, err)
	}
	_, err = h.accounts.UpdateAssistantAccount(ctx, admin.User.ID, serviceaccounts.AssistantProfile{DisplayName: "Ada"})
	if !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("renamed a person: %v", err)
	}
}

func TestDisablingAPersonDisablesTheirAssistants(t *testing.T) {
	var ended []uuid.UUID
	h := newHarness(t, identity.WithAccessEnded(func(_ context.Context, id uuid.UUID) { ended = append(ended, id) }))
	admin := h.Admin()
	invite, _ := h.Invitations.Invite(h.As(admin.Token), "bob@example.org", identity.RoleMember)
	bob, _ := h.Register(invite.Link, "Bob")
	ctx := h.As(admin.Token)
	mine, _ := h.accounts.CreateAssistantAccount(ctx, serviceaccounts.NewAssistantAccount{
		ID: uuid.NewV7(), DisplayName: "Bob's helper", OwnerID: &bob.User.ID, CreatedBy: bob.User.ID,
	})
	org, _ := h.accounts.CreateAssistantAccount(ctx, serviceaccounts.NewAssistantAccount{ID: uuid.NewV7(), DisplayName: "Org helper", CreatedBy: admin.User.ID})

	if _, err := h.Accounts.DisableUser(ctx, bob.User.ID); err != nil {
		t.Fatal(err)
	}
	if u, _ := h.accounts.AssistantAccount(ctx, mine.ID); !u.Disabled {
		t.Errorf("Bob's assistant stays enabled")
	}
	if u, _ := h.accounts.AssistantAccount(ctx, org.ID); u.Disabled {
		t.Errorf("the organization's assistant was disabled")
	}
	if len(ended) != 2 {
		t.Errorf("access ended for %v, want Bob and his assistant", ended)
	}

	enabled, err := h.accounts.SetAssistantDisabled(ctx, mine.ID, false)
	if err != nil || enabled.Disabled {
		t.Errorf("enable %+v, %v", enabled, err)
	}
	if _, err := h.accounts.SetAssistantDisabled(ctx, bob.User.ID, false); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("enabled a person as assistant: %v", err)
	}
}

func TestEveryoneSeesAPersonsAssistantButOnlyTheOwnerAndAdminsAddIt(t *testing.T) {
	h := newHarness(t)
	admin := h.Admin()
	invite, _ := h.Invitations.Invite(h.As(admin.Token), "bob@example.org", identity.RoleMember)
	bob, _ := h.Register(invite.Link, "Bob")
	invite, _ = h.Invitations.Invite(h.As(admin.Token), "carla@example.org", identity.RoleMember)
	carla, _ := h.Register(invite.Link, "Carla")
	mine, _ := h.accounts.CreateAssistantAccount(h.As(bob.Token), serviceaccounts.NewAssistantAccount{
		ID: uuid.NewV7(), DisplayName: "Bob's helper", OwnerID: &bob.User.ID, CreatedBy: bob.User.ID,
	})
	org, _ := h.accounts.CreateAssistantAccount(h.As(admin.Token), serviceaccounts.NewAssistantAccount{
		ID: uuid.NewV7(), DisplayName: "Org helper", CreatedBy: admin.User.ID,
	})

	for name, c := range map[string]struct {
		token string
		adds  bool
	}{"the owner": {bob.Token, true}, "an admin": {admin.Token, true}, "another person": {carla.Token, false}} {
		ctx := h.As(c.token)
		directory, _ := h.People.Directory(ctx)
		// The name shows to everyone (a shared channel); the flag tells
		// pickers whether to offer it.
		if e, ok := entry(directory, mine.ID); !ok || e.DisplayName != "Bob's helper" || e.Initials != "BH" || e.Addable != c.adds {
			t.Errorf("%s: Bob's assistant %+v, listed %v", name, e, ok)
		}
		if e, ok := entry(directory, org.ID); !ok || !e.Addable {
			t.Errorf("%s: the organization's assistant %+v, listed %v", name, e, ok)
		}
		err := h.Service.Addable(ctx, []uuid.UUID{mine.ID})
		if c.adds && err != nil || !c.adds && !errors.Is(err, identity.ErrNotFound) {
			t.Errorf("%s adds Bob's assistant: %v", name, err)
		}
		if err := h.Service.Addable(ctx, []uuid.UUID{org.ID, bob.User.ID}); err != nil {
			t.Errorf("%s adds the organization's assistant and Bob: %v", name, err)
		}
	}
	if _, err := h.accounts.SetAssistantDisabled(h.As(admin.Token), org.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := h.Service.Addable(h.As(bob.Token), []uuid.UUID{org.ID}); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("a disabled assistant is added: %v", err)
	}
	if _, err := h.accounts.SetAssistantDisabled(h.As(admin.Token), mine.ID, true); err != nil {
		t.Fatal(err)
	}
	manages(t, h, []uuid.UUID{mine.ID, org.ID, bob.User.ID}, map[string]managed{
		"the owner": {bob.Token, []uuid.UUID{mine.ID}}, "an admin": {admin.Token, []uuid.UUID{mine.ID, org.ID}}, "another person": {carla.Token, nil},
	})
}

type managed struct {
	token string
	want  []uuid.UUID
}

// manages checks who manages which of ids, disabled ones too: an owner
// their own, an admin every assistant.
func manages(t *testing.T, h *harness, ids []uuid.UUID, cases map[string]managed) {
	t.Helper()
	for name, c := range cases {
		got, err := h.Service.Manages(h.As(c.token), ids)
		slices.SortFunc(got, uuid.UUID.Compare)
		slices.SortFunc(c.want, uuid.UUID.Compare)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s manages %v, %v", name, got, err)
		}
	}
}

func entry(entries []identity.Person, id uuid.UUID) (identity.Person, bool) {
	for _, e := range entries {
		if e.ID == id {
			return e, true
		}
	}
	return identity.Person{}, false
}

func TestAnAssistantsProfileShowsItsOwnerAndInitials(t *testing.T) {
	h := newHarness(t)
	admin := h.Admin()
	bob := h.Member()
	asBob := h.As(bob.Token)
	mine, err := h.accounts.CreateAssistantAccount(asBob, serviceaccounts.NewAssistantAccount{
		ID: uuid.NewV7(), DisplayName: "Notes", OwnerID: new(bob.User.ID), CreatedBy: bob.User.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	seen, err := h.People.Profile(h.As(admin.Token), mine.ID)
	if err != nil || seen.OwnerID == nil || *seen.OwnerID != bob.User.ID || seen.Initials != "N" {
		t.Fatalf("profile %+v, %v", seen, err)
	}
	if !seen.Addable {
		t.Error("an admin cannot add a member's assistant")
	}
	if _, err := h.accounts.UpdateAssistantAccount(asBob, mine.ID, serviceaccounts.AssistantProfile{DisplayName: "Notebook"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(h.Store.Events(), identity.ProfileEvent(mine.ID)) {
		t.Error("a renamed assistant was not announced")
	}
}

// Disabling a person tells of them and of the assistants that go with
// them (account.disabled), so chat ends what those observed; enabling them
// again tells of them (account.enabled), so their direct conversations
// take messages again.
func TestDisablingAnOwnerAnnouncesItsAssistantsAsDisabled(t *testing.T) {
	h := newHarness(t)
	admin := h.Admin()
	bob := h.Member()
	mine, err := h.accounts.CreateAssistantAccount(h.As(bob.Token), serviceaccounts.NewAssistantAccount{
		ID: uuid.NewV7(), DisplayName: "Notes", OwnerID: new(bob.User.ID), CreatedBy: bob.User.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Accounts.DisableUser(h.As(admin.Token), bob.User.ID); err != nil {
		t.Fatal(err)
	}
	var disabled []uuid.UUID
	for _, e := range h.Store.Events() {
		if e.Type == identity.AccountDisabled && e.Topic == identity.UserTopic(e.UserID) {
			disabled = append(disabled, e.UserID)
		}
	}
	if !slices.Contains(disabled, bob.User.ID) || !slices.Contains(disabled, mine.ID) {
		t.Errorf("disabled %v, want bob %v and his assistant %v", disabled, bob.User.ID, mine.ID)
	}
	if _, err := h.Accounts.EnableUser(h.As(admin.Token), bob.User.ID); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(h.Store.Events(), func(e identity.Event) bool {
		return e.Type == identity.AccountEnabled && e.Topic == identity.UserTopic(bob.User.ID) && e.UserID == bob.User.ID
	}) {
		t.Error("enabling bob told nobody")
	}
}

// AdminIDs names the enabled admins and nobody else.
func TestAdminIDsAreTheEnabledAdmins(t *testing.T) {
	h := newHarness(t)
	admin := h.Admin()
	h.Member()
	got, err := h.Service.AdminIDs(t.Context())
	if err != nil || !slices.Equal(got, []uuid.UUID{admin.User.ID}) {
		t.Errorf("%v, %v; want %v", got, err, admin.User.ID)
	}
}
