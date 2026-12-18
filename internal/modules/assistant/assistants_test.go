// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"errors"
	"strings"
	"testing"
	"uuid"

	idaccounts "github.com/data-insights-ai/aiyori/internal/identity/accounts"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// A template's instructions are held to an assistant's limit before
// anyone applies it.
func TestInstructionsAreCheckedWithoutAnAssistant(t *testing.T) {
	err := assistant.CheckInstructions("Summarize the thread.")
	if err != nil {
		t.Errorf("short: %v", err)
	}
	err = assistant.CheckInstructions(strings.Repeat("a", 20001))
	if !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("too long: %v", err)
	}
}

// A template's skill part is checked by the format the module is built
// with; a service built without one refuses every skill.
func TestSkillsAreCheckedByTheFormatTheServiceHas(t *testing.T) {
	format := func(files map[string][]byte) error {
		if _, ok := files["SKILL.md"]; !ok {
			return assistant.ErrInvalidInput
		}
		return nil
	}
	s := assistant.NewService(nil, nil, nil, nil, assistant.WithSkillFormat(format))
	err := s.CheckSkill(map[string][]byte{"SKILL.md": []byte("x")})
	if err != nil {
		t.Errorf("a skill: %v", err)
	}
	err = s.CheckSkill(map[string][]byte{"a.md": []byte("x")})
	if !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("no SKILL.md: %v", err)
	}
	err = assistant.NewService(nil, nil, nil, nil).CheckSkill(map[string][]byte{"SKILL.md": []byte("x")})
	if err == nil {
		t.Error("checked without a format")
	}
}

func TestAnAdminCreatesAnOrganizationAssistantEveryoneSees(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	bob, _ := h.member()
	a := h.create(admin, assistant.OwnerOrganization, "Release Helper")
	if a.OwnerID != nil || a.Initials != "RH" || a.Model != "claude-sonnet-5-5" || a.Instructions != "Be brief." || a.Disabled {
		t.Fatalf("created %+v", a)
	}
	_, err := h.service.Create(bob, sonnet(assistant.OwnerOrganization, "x"))
	if !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a member created an organization assistant: %v", err)
	}
	listed, err := h.service.Assistants(bob)
	if err != nil || len(listed) != 1 || listed[0].ID != a.ID {
		t.Errorf("bob sees %+v, %v", listed, err)
	}
	if _, err := h.service.Update(bob, a.ID, assistant.Change{Instructions: new("Be rude.")}); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a member changed it: %v", err)
	}
	directory, _ := h.identities.Directory(bob)
	if !containsAssistant(directory, a.ID) {
		t.Errorf("not in the directory: %+v", directory)
	}
}

func containsAssistant(users []identity.Person, id uuid.UUID) bool {
	for _, u := range users {
		if u.ID == id && u.Kind == identity.KindAssistant {
			return true
		}
	}
	return false
}

func TestAPersonsAssistantIsSeenByTheOwnerAndAdminsOnly(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	bob, bobID := h.member()
	carla, _ := h.member()
	mine := h.create(bob, assistant.OwnerMe, "Bob's helper")
	if mine.OwnerID == nil || *mine.OwnerID != bobID {
		t.Fatalf("owner %v", mine.OwnerID)
	}
	if _, err := h.service.Assistant(carla, mine.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("carla sees it: %v", err)
	}
	if listed, _ := h.service.Assistants(carla); len(listed) != 0 {
		t.Errorf("carla lists %+v", listed)
	}
	if listed, _ := h.service.Assistants(admin); len(listed) != 1 {
		t.Errorf("the admin lists %+v", listed)
	}
	if _, err := h.service.SetDisabled(admin, mine.ID, true); err != nil {
		t.Errorf("an admin disables it: %v", err)
	}
	if a, err := h.service.SetDisabled(bob, mine.ID, false); err != nil || a.Disabled {
		t.Errorf("the owner enables it: %+v, %v", a, err)
	}
}

func TestOnlyPeopleOwnAssistants(t *testing.T) {
	h := newHarness(t)
	service, _ := h.account(identity.KindService, identity.RoleMember)
	_, err := h.service.Create(service, sonnet(assistant.OwnerMe, "x"))
	if !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a service account owns one: %v", err)
	}
	_, err = h.service.Create(h.admin(), sonnet("someone", "x"))
	if !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("unknown owner: %v", err)
	}
}

func TestAnUpdateChangesWhatItNames(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	a := h.create(admin, assistant.OwnerOrganization, "Release Helper")
	changed, err := h.service.Update(admin, a.ID, assistant.Change{DisplayName: new("Support"), Model: new("claude-haiku-5")})
	if err != nil || changed.DisplayName != "Support" || changed.Initials != "RH" || changed.Model != "claude-haiku-5" || changed.Instructions != "Be brief." {
		t.Fatalf("changed %+v, %v", changed, err)
	}
	changed, err = h.service.Update(admin, a.ID, assistant.Change{Initials: new(""), Instructions: new("")})
	if err != nil || changed.Initials != "S" || changed.Instructions != "" {
		t.Errorf("initials from the name, no instructions: %+v, %v", changed, err)
	}
	if got, _ := h.service.Assistant(admin, a.ID); got.DisplayName != "Support" || got.Model != "claude-haiku-5" {
		t.Errorf("stored %+v", got)
	}
}

func TestInvalidSettingsAreRefusedBeforeAnythingIsStored(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	for _, in := range []assistant.NewAssistant{
		{DisplayName: "x", Owner: assistant.OwnerOrganization, Provider: "anthropic", Model: "gpt-unknown"},
		{DisplayName: "x", Owner: assistant.OwnerOrganization, Provider: "openai", Model: "claude-sonnet-5-5"},
		{DisplayName: "x", Owner: assistant.OwnerOrganization, Provider: "anthropic", Model: "claude-sonnet-5-5", Instructions: strings.Repeat("a", 20001)},
	} {
		if _, err := h.service.Create(admin, in); !errors.Is(err, assistant.ErrInvalidInput) {
			t.Errorf("%.40v: %v", in, err)
		}
	}
	_, err := h.service.Create(admin, sonnet(assistant.OwnerOrganization, " "))
	if !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("empty name: %v", err)
	}
	if listed, _ := h.service.Assistants(admin); len(listed) != 0 || h.store.Len() != 0 {
		t.Errorf("a refused create left %+v and %d settings", listed, h.store.Len())
	}
	a := h.create(admin, assistant.OwnerOrganization, "Helper")
	if _, err := h.service.Update(admin, a.ID, assistant.Change{Model: new("gpt-unknown")}); !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("unknown model: %v", err)
	}
	if _, err := h.service.Update(admin, a.ID, assistant.Change{Provider: new("openai")}); !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("a provider without the model: %v", err)
	}
	if got, err := h.service.Update(admin, a.ID, assistant.Change{Provider: new("openai"), Model: new("gpt-6")}); err != nil || got.Provider != "openai" {
		t.Errorf("provider and model together: %+v, %v", got, err)
	}
}

func TestAKeyMayDisableButNotEnable(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	a := h.create(admin, assistant.OwnerOrganization, "Helper")
	key := viaKey(admin, identity.ScopeAssistantWrite, identity.ScopeAssistantAdminWrite)
	if _, err := h.service.SetDisabled(key, a.ID, true); err != nil {
		t.Fatalf("disable with a key: %v", err)
	}
	if _, err := h.service.SetDisabled(key, a.ID, false); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("enable with a key: %v", err)
	}
	if _, err := h.service.SetDisabled(viaKey(admin, identity.ScopeAssistantWrite), a.ID, true); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("an admin's key without the admin scope: %v", err)
	}
	_, err := h.service.SetDisabled(viaKey(admin, identity.ScopeAssistantWrite, identity.ScopeAssistantAdminRead, identity.ScopeChatAdminWrite), a.ID, true)
	if !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("an admin's key with admin scopes of another area or level: %v", err)
	}
	if _, err := h.service.Assistant(admin, uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("unknown id: %v", err)
	}
}

func TestTheCatalogNeedsASignedInCaller(t *testing.T) {
	h := newHarness(t)
	if _, err := h.service.Models(t.Context(), false); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Errorf("anonymous: %v", err)
	}
	bob, _ := h.member()
	c, err := h.service.Models(bob, false)
	if err != nil || len(c) != 4 {
		t.Fatalf("catalog %+v, %v", c, err)
	}
	// The configured key is anthropic's; openai has none until someone adds one.
	if !c[0].Keyed || c[3].Provider != "openai" || c[3].Keyed {
		t.Errorf("catalog %+v", c)
	}
	if _, err := h.bills.CreateKey(bob, billing.NewKey{Scope: runs.ScopePerson, Provider: "openai", Secret: "sk-openai-123456"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := h.service.Models(bob, false); c[3].Keyed {
		t.Errorf("bob's own key counts under the organization's policy: %+v", c[3])
	}
	if _, err := h.bills.SetPolicy(h.admin(), billing.PolicyMixed); err != nil {
		t.Fatal(err)
	}
	if c, _ := h.service.Models(bob, false); !c[3].Keyed {
		t.Errorf("bob's own openai key is not counted: %+v", c[3])
	}
}

func TestAChangeOnAStaleVersionIsRefused(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	a := h.create(admin, assistant.OwnerOrganization, "Helper")
	if a.Version != 1 {
		t.Fatalf("version %d", a.Version)
	}
	first, err := h.service.Update(admin, a.ID, assistant.Change{Version: 1, Instructions: new("First.")})
	if err != nil || first.Version != 2 {
		t.Fatalf("first change %+v, %v", first, err)
	}
	if _, err := h.service.Update(admin, a.ID, assistant.Change{Version: 1, Instructions: new("Second.")}); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("a change on version 1: %v", err)
	}
	if got, _ := h.service.Assistant(admin, a.ID); got.Instructions != "First." || got.Version != 2 {
		t.Errorf("stored %+v", got)
	}
	// A write racing past the read is refused by the store.
	stale := first.Settings
	stale.Version = 1
	if err := h.store.UpdateSettings(t.Context(), stale); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("a stale write: %v", err)
	}
}

// Marking a default replaces the owner's one before, leaves the version
// alone, and the organization's is an admin's to mark.
func TestOneDefaultPerOwner(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	ada, _ := h.member()
	org := h.create(admin, assistant.OwnerOrganization, "Helper")
	first := h.create(ada, assistant.OwnerMe, "First")
	second := h.create(ada, assistant.OwnerMe, "Second")
	on := true
	if _, err := h.service.Update(ada, org.ID, assistant.Change{Default: &on}); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a member marks the organization's: %v", err)
	}
	for _, id := range []uuid.UUID{org.ID, first.ID} {
		ctx := ada
		if id == org.ID {
			ctx = admin
		}
		if got, err := h.service.Update(ctx, id, assistant.Change{Default: &on}); err != nil || !got.Default || got.Version != 1 {
			t.Errorf("mark %v: %+v, %v", id, got, err)
		}
	}
	if _, err := h.service.Update(ada, second.ID, assistant.Change{Default: &on}); err != nil {
		t.Fatal(err)
	}
	list, err := h.service.Assistants(admin)
	if err != nil {
		t.Fatal(err)
	}
	marked := map[uuid.UUID]bool{}
	for _, a := range list {
		marked[a.ID] = a.Default
	}
	if !marked[org.ID] || marked[first.ID] || !marked[second.ID] {
		t.Errorf("defaults %v", marked)
	}
	// Three created, three marked: each may change who answers commands.
	if n := h.menus.changed.Load(); n != 6 {
		t.Errorf("menus told %d times", n)
	}
}

// Disabling a person disables their assistants in identity; the menus
// hear of it, so none offers a command that would then fail.
func TestDisablingAnOwnerTellsTheMenus(t *testing.T) {
	h := newHarness(t)
	admin := h.admin()
	ada, adaID := h.member()
	_, bobID := h.member()
	h.create(ada, assistant.OwnerMe, "Mine")
	before := h.menus.changed.Load()
	if _, err := idaccounts.New(h.identities.Core(), h.accounts).DisableUser(admin, bobID); err != nil {
		t.Fatal(err)
	}
	if n := h.menus.changed.Load(); n != before {
		t.Errorf("a person without assistants: told %d times", n-before)
	}
	if _, err := idaccounts.New(h.identities.Core(), h.accounts).DisableUser(admin, adaID); err != nil {
		t.Fatal(err)
	}
	if n := h.menus.changed.Load(); n != before+1 {
		t.Errorf("a person with one assistant: told %d times", n-before)
	}
}

// An assistant's owner is read without a caller, for what is told outside
// any request; one that does not exist is not found.
func TestAnAssistantsOwnerIsReadWithoutACaller(t *testing.T) {
	h := newHarness(t)
	bob, bobID := h.member()
	mine := h.create(bob, assistant.OwnerMe, "Bob's helper")
	if owner, err := h.service.OwnerOf(t.Context(), mine.ID); err != nil || owner == nil || *owner != bobID {
		t.Errorf("owner %v, %v", owner, err)
	}
	if _, err := h.service.OwnerOf(t.Context(), uuid.NewV7()); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an unknown assistant: %v", err)
	}
}

// CheckNew refuses what Create would, without creating anything.
func TestANewAssistantIsCheckedWithoutCreatingIt(t *testing.T) {
	h := newHarness(t)
	bob, _ := h.member()
	if err := h.service.CheckNew(bob, sonnet(assistant.OwnerMe, "Standup")); err != nil {
		t.Errorf("a person's own: %v", err)
	}
	if err := h.service.CheckNew(bob, sonnet(assistant.OwnerOrganization, "Standup")); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a member creates the organization's: %v", err)
	}
	if err := h.service.CheckNew(bob, sonnet(assistant.OwnerMe, " ")); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("no name: %v", err)
	}
	in := sonnet(assistant.OwnerMe, "Standup")
	in.Model = "gpt-unknown"
	if err := h.service.CheckNew(bob, in); !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("unknown model: %v", err)
	}
	if listed, _ := h.service.Assistants(h.admin()); len(listed) != 0 {
		t.Errorf("created %+v", listed)
	}
}
