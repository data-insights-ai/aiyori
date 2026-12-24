// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package hooks_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// viaKey is id's key with scopes, by default one that approves calls.
func viaKey(id uuid.UUID, scopes ...string) context.Context {
	if scopes == nil {
		scopes = []string{identity.ScopeAssistantWrite, identity.ScopeAssistantConfirmationWrite}
	}
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleMember, KeyID: uuid.NewV7(), Scopes: scopes})
}

// mailWaits stores a send to Ann that waits for ada, offering levels.
func (w *world) mailWaits(t *testing.T, ada uuid.UUID, levels ...runs.Level) runs.Confirmation {
	t.Helper()
	c := runs.Confirmation{
		ID: uuid.NewV7(), Job: chat.AnswerJob{ReplyID: uuid.NewV7(), ChannelID: w.ch.channel, RequestedBy: ada, AssistantID: w.as.assistant},
		Call:  runs.ToolCall{ID: "1", Name: "my_mail_send", Input: map[string]any{"to": []any{"ann@example.com"}}},
		State: runs.ConfirmationPending, CreatedAt: w.now, ExpiresAt: w.now.Add(time.Hour),
		Ask: runs.Ask{Reason: runs.AskAfterResult, Levels: levels, Destinations: []runs.Destination{{Kind: "mail", Value: "ann@example.com"}}},
	}
	if err := w.store.Ask(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	return c
}

// A yes with always stores the person's trust rule, at a level the card
// offered and for targets among the call's destinations; choosing again
// renews it in place.
func TestAYesWithAlwaysStoresThePersonsRule(t *testing.T) {
	w := newWorld()
	ada := uuid.NewV7()
	c := w.mailWaits(t, ada, runs.LevelTarget, runs.LevelTool)
	if _, err := w.service.Decide(as(ada, identity.RoleMember), c.ID, c.Call.Hash(), true, false,
		&hooks.Always{Level: runs.LevelAll}); !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("a level the card did not offer: %v", err)
	}
	if _, err := w.service.Decide(as(ada, identity.RoleMember), c.ID, c.Call.Hash(), true, false,
		&hooks.Always{Level: runs.LevelTarget, Targets: []string{"mail:@evil.example"}}); !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("a target that is no destination of the call: %v", err)
	}
	if _, err := w.service.Decide(as(ada, identity.RoleMember), c.ID, c.Call.Hash(), false, false,
		&hooks.Always{Level: runs.LevelTool}); !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("always with a refusal: %v", err)
	}
	if _, err := w.service.Decide(as(ada, identity.RoleMember), c.ID, c.Call.Hash(), true, false,
		&hooks.Always{Level: runs.LevelTarget, Targets: []string{"mail:@example.com"}}); err != nil {
		t.Fatal(err)
	}
	rules, err := w.service.Hooks(as(ada, identity.RoleMember), hooks.Filter{Scope: hooks.ScopePerson})
	if err != nil || len(rules) != 1 || rules[0].Action != hooks.ActionTrust ||
		rules[0].Trust.Level != runs.LevelTarget || rules[0].Targets[0] != "mail:@example.com" {
		t.Fatalf("rules %+v: %v", rules, err)
	}
	again := w.mailWaits(t, ada, runs.LevelTarget)
	if _, err := w.service.Decide(as(ada, identity.RoleMember), again.ID, again.Call.Hash(), true, false,
		&hooks.Always{Level: runs.LevelTarget, Targets: []string{"mail:@example.com"}}); err != nil {
		t.Fatal(err)
	}
	if rules, _ := w.service.Hooks(as(ada, identity.RoleMember), hooks.Filter{Scope: hooks.ScopePerson}); len(rules) != 1 {
		t.Errorf("a renewed rule was added: %+v", rules)
	}
}

// An API key never makes a trust rule, neither through a decision nor
// directly; it lists and removes them.
func TestAnAPIKeyMakesNoTrustRule(t *testing.T) {
	w := newWorld()
	ada := uuid.NewV7()
	c := w.mailWaits(t, ada, runs.LevelTool)
	_, err := w.service.Decide(viaKey(ada), c.ID, c.Call.Hash(), true, false, &hooks.Always{Level: runs.LevelTool})
	if !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a key's always: %v", err)
	}
	rule := hooks.Hook{Scope: hooks.ScopePerson, Name: "all", Action: hooks.ActionTrust, Trust: hooks.Trust{Level: runs.LevelAll}}
	if _, err := w.service.Create(viaKey(ada), rule); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a key's trust rule: %v", err)
	}
	made, err := w.service.Create(as(ada, identity.RoleMember), rule)
	if err != nil || made.Trust.ExpiresAt == nil || !made.Trust.ExpiresAt.Equal(w.now.AddDate(0, 0, hooks.BlanketDays)) {
		t.Fatalf("%+v: %v", made, err)
	}
	if err := w.service.Delete(viaKey(ada), made.ID); err != nil {
		t.Errorf("a key revokes: %v", err)
	}
}

// A person's rule for a conversation holds only in one they are in:
// one that does not exist, or that they only see, is refused.
func TestARuleForAConversationNeedsItsMember(t *testing.T) {
	w := newWorld()
	ada := uuid.NewV7()
	outside := uuid.NewV7()
	w.ch.others[outside] = false
	rule := hooks.Hook{
		Scope: hooks.ScopePerson, Name: "here", Action: hooks.ActionTrust, Tools: []string{"my_mail_send"},
		Trust: hooks.Trust{Level: runs.LevelConversation},
	}
	for name, id := range map[string]uuid.UUID{"unknown": uuid.NewV7(), "not a member": outside} {
		rule.Trust.ChannelID = id
		if _, err := w.service.Create(as(ada, identity.RoleMember), rule); !errors.Is(err, assistant.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
	rule.Trust.ChannelID = w.ch.channel
	if _, err := w.service.Create(as(ada, identity.RoleMember), rule); err != nil {
		t.Errorf("a member: %v", err)
	}
}

// The organization's policy: everyone reads it, admins set it, and a
// person's blanket rule is refused while it is off.
func TestThePolicyIsTheAdminsAndCapsNewRules(t *testing.T) {
	w := newWorld()
	ada, admin := uuid.NewV7(), uuid.NewV7()
	off := hooks.DefaultPolicy()
	off.Blanket = false
	off.MaxLevels = map[string]runs.Level{"mail": runs.LevelTarget}
	if _, err := w.service.SetPolicy(as(ada, identity.RoleMember), off); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a member set it: %v", err)
	}
	bad := off
	bad.MaxLevels = map[string]runs.Level{"fax": runs.LevelTool}
	if _, err := w.service.SetPolicy(as(admin, identity.RoleAdmin), bad); !errors.Is(err, assistant.ErrInvalidInput) {
		t.Errorf("an unknown group: %v", err)
	}
	if _, err := w.service.SetPolicy(as(admin, identity.RoleAdmin), off); err != nil {
		t.Fatal(err)
	}
	if got, err := w.service.Policy(as(ada, identity.RoleMember)); err != nil || got.Blanket || got.UpdatedBy != admin {
		t.Errorf("%+v: %v", got, err)
	}
	rule := hooks.Hook{Scope: hooks.ScopePerson, Name: "all", Action: hooks.ActionTrust, Trust: hooks.Trust{Level: runs.LevelAll}}
	if _, err := w.service.Create(as(ada, identity.RoleMember), rule); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a blanket rule while off: %v", err)
	}
}

// A yes whose rule cannot be stored still holds, so its decision is in
// the audit log all the same.
func TestAYesIsAuditedWhenItsRuleCannotBeStored(t *testing.T) {
	w := newWorld()
	ada := uuid.NewV7()
	for i := range 50 {
		rule := deny(hooks.ScopePerson, uuid.UUID{})
		rule.Name = strconv.Itoa(i)
		if _, err := w.service.Create(as(ada, identity.RoleMember), rule); err != nil {
			t.Fatal(err)
		}
	}
	c := w.mailWaits(t, ada, runs.LevelTool)
	if _, err := w.service.Decide(as(ada, identity.RoleMember), c.ID, c.Call.Hash(), true, false,
		&hooks.Always{Level: runs.LevelTool}); !errors.Is(err, assistant.ErrConflict) {
		t.Fatalf("a full scope: %v", err)
	}
	if !slices.ContainsFunc(w.audit.Entries(), func(e audit.Entry) bool { return e.Action == audit.AssistantConfirmed }) {
		t.Error("the yes was not audited")
	}
}

// A key lets assistants do no more on their own: it removes no rule that
// limits them and widens no cap of the policy, even an admin's; it still
// narrows the policy.
func TestAnAPIKeyWidensNothing(t *testing.T) {
	w := newWorld()
	ada := uuid.NewV7()
	limit, err := w.service.Create(as(ada, identity.RoleMember), deny(hooks.ScopePerson, uuid.UUID{}))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.service.Delete(viaKey(ada), limit.ID); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a key removed a denial: %v", err)
	}
	admin := identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin, KeyID: uuid.NewV7(),
		Scopes: []string{identity.AdminScope("assistant:write")}}.ForOperation("assistant:write")
	key := identity.WithPrincipal(context.Background(), admin)
	narrow := hooks.DefaultPolicy()
	narrow.Blanket = false
	if _, err := w.service.SetPolicy(key, narrow); err != nil {
		t.Fatalf("a key narrows: %v", err)
	}
	if _, err := w.service.SetPolicy(key, hooks.DefaultPolicy()); !errors.Is(err, assistant.ErrForbidden) {
		t.Errorf("a key allowed rules for every tool again: %v", err)
	}
}

// A standing yes lets a tool write in a run nobody waits on only where
// the policy lets a rule for targets do so, and reaches outside mail only
// where the policy does not keep mail inside.
func TestAStandingYesHoldsWithinThePolicy(t *testing.T) {
	allowing := hooks.DefaultPolicy()
	allowing.Unattended = true
	capped := allowing
	capped.MaxLevels = map[string]runs.Level{"mail": runs.LevelConversation}
	inside := allowing
	inside.InternalMailOnly, inside.InternalDomains = true, []string{"example.com"}
	for name, c := range map[string]struct {
		policy     hooks.Policy
		recipients []string
		want       bool
	}{
		"by default none":     {hooks.DefaultPolicy(), nil, false},
		"unattended":          {allowing, []string{"eve@elsewhere.example"}, true},
		"a lower cap":         {capped, nil, false},
		"a colleague":         {inside, []string{"Ann@Example.com"}, true},
		"one of them outside": {inside, []string{"ann@example.com", "eve@elsewhere.example"}, false},
	} {
		w := newWorld()
		if _, err := w.service.SetPolicy(as(uuid.NewV7(), identity.RoleAdmin), c.policy); err != nil {
			t.Fatal(err)
		}
		got, err := w.service.StandingYes(t.Context(), "mail", c.recipients)
		if err != nil || got != c.want {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}
