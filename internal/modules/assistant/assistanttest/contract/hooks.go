// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// hooksCases are what a hooks.Store holds of the hooks and the trust
// policy, and the trust uses of what the rules let run.
var hooksCases = cases{
	{"a hook is stored, one name per owner, replaced and deleted", storedHooks},
	{"the hooks are listed per owner and counted, the most first", ownedHooks},
	{"a run passes the organization's, its assistant's and its place's hooks", boundHooks},
	{"the trust policy is the default until set", trustPolicy},
	{"a trust rule's uses stay within its caps for an hour", trustUses},
}

var hookEvent = assistant.Event{Type: assistant.HookChanged}

// hook is a hook of scope and owner named name, made at minute.
func hook(scope hooks.Scope, owner uuid.UUID, name string, minute int) hooks.Hook {
	return hooks.Hook{ID: uuid.NewV7(), Scope: scope, OwnerID: owner, Name: name, Action: hooks.ActionDeny, Tools: []string{"mail_send"}, Targets: []string{},
		Priority: 10, Mode: hooks.ModeActive, CreatedBy: uuid.NewV7(), CreatedAt: at(minute)}
}

// insertHook stores h.
func insertHook(t *testing.T, s Stores, h hooks.Hook) hooks.Hook {
	t.Helper()
	if err := s.Hooks.InsertHook(t.Context(), h, hookEvent); err != nil {
		t.Fatal(err)
	}
	return h
}

func hookIDs(list []hooks.Hook) []uuid.UUID {
	out := make([]uuid.UUID, len(list))
	for i, h := range list {
		out[i] = h.ID
	}
	return out
}

func storedHooks(t *testing.T, s Stores) {
	ctx, channel := t.Context(), uuid.NewV7()
	in := hook(hooks.ScopeChannel, channel, "No mail", 1)
	in.Action, in.Pattern, in.Mode, in.Targets = hooks.ActionRedact, "[0-9]{4}", hooks.ModeAudit, []string{"mail:ann@example.com"}
	insertHook(t, s, in)
	got := must(s.Hooks.Hook(ctx, in.ID))(t)
	if got.Scope != hooks.ScopeChannel || got.OwnerID != channel || got.Name != "No mail" || got.Action != hooks.ActionRedact ||
		!slices.Equal(got.Tools, in.Tools) || !slices.Equal(got.Targets, in.Targets) || got.Pattern != in.Pattern ||
		got.Priority != 10 || got.Mode != hooks.ModeAudit || got.Trust.Level != "" || got.CreatedBy != in.CreatedBy || !got.CreatedAt.Equal(at(1)) {
		t.Errorf("stored: %+v", got)
	}
	if err := s.Hooks.InsertHook(ctx, hook(hooks.ScopeChannel, channel, "No mail", 2), hookEvent); !errors.Is(err, assistant.ErrConflict) {
		t.Errorf("the name again: %v", err)
	}
	insertHook(t, s, hook(hooks.ScopeChannel, uuid.NewV7(), "No mail", 2))
	replacing := hook(hooks.ScopeChannel, channel, "No mail", 3)
	if err := s.Hooks.ReplaceHook(ctx, replacing, hookEvent); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Hooks.Hook(ctx, in.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("the replaced hook: %v", err)
	}
	if got := hookIDs(must(s.Hooks.Hooks(ctx, hooks.ScopeChannel, channel))(t)); !slices.Equal(got, []uuid.UUID{replacing.ID}) {
		t.Errorf("the channel's after: %v", got)
	}
	fresh := hook(hooks.ScopeChannel, channel, "New", 4)
	if err := s.Hooks.ReplaceHook(ctx, fresh, hookEvent); err != nil {
		t.Fatal(err)
	}
	if err := s.Hooks.DeleteHook(ctx, fresh.ID, hookEvent); err != nil {
		t.Fatal(err)
	}
	if err := s.Hooks.DeleteHook(ctx, fresh.ID, hookEvent); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("deleted again: %v", err)
	}
}

func ownedHooks(t *testing.T, s Stores) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	late := insertHook(t, s, hook(hooks.ScopePerson, ada, "late", 5))
	early := insertHook(t, s, hook(hooks.ScopePerson, ada, "early", 1))
	insertHook(t, s, hook(hooks.ScopePerson, bob, "bob", 1))
	org := insertHook(t, s, hook(hooks.ScopeOrganization, uuid.UUID{}, "org", 1))
	if got := hookIDs(must(s.Hooks.Hooks(ctx, hooks.ScopePerson, ada))(t)); !slices.Equal(got, []uuid.UUID{early.ID, late.ID}) {
		t.Errorf("ada's, oldest first: %v", got)
	}
	if got := hookIDs(must(s.Hooks.Hooks(ctx, hooks.ScopeOrganization, uuid.UUID{}))(t)); !slices.Equal(got, []uuid.UUID{org.ID}) {
		t.Errorf("the organization's: %v", got)
	}
	owners := must(s.Hooks.Owners(ctx, hooks.ScopePerson))(t)
	if len(owners) != 2 || owners[0] != (hooks.Owner{ID: ada, Hooks: 2}) || owners[1] != (hooks.Owner{ID: bob, Hooks: 1}) {
		t.Errorf("the people's, the most first: %+v", owners)
	}
}

func boundHooks(t *testing.T, s Stores) {
	ctx, bot, channel, ada, asker := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	org := insertHook(t, s, hook(hooks.ScopeOrganization, uuid.UUID{}, "org", 1))
	assistantHook := insertHook(t, s, hook(hooks.ScopeAssistant, bot, "bot", 2))
	channelHook := insertHook(t, s, hook(hooks.ScopeChannel, channel, "channel", 3))
	personHook := insertHook(t, s, hook(hooks.ScopePerson, ada, "ada", 4))
	insertHook(t, s, hook(hooks.ScopePerson, asker, "asker's own", 5))
	trust := hook(hooks.ScopePerson, asker, "asker trusts", 6)
	trust.Action, trust.Trust = hooks.ActionTrust, hooks.Trust{Level: runs.LevelTool}
	insertHook(t, s, trust)
	insertHook(t, s, hook(hooks.ScopeAssistant, uuid.NewV7(), "another bot", 7))
	if got := hookIDs(must(s.Hooks.Bound(ctx, runs.RunScope{AssistantID: bot, ChannelID: channel, AskerID: asker}))(t)); !slices.Equal(got,
		[]uuid.UUID{org.ID, assistantHook.ID, channelHook.ID, trust.ID}) {
		t.Errorf("a mention's, the asker's trust rule with them: %v", got)
	}
	if got := hookIDs(must(s.Hooks.Bound(ctx, runs.RunScope{AssistantID: bot, PersonID: ada, AskerID: ada}))(t)); !slices.Equal(got,
		[]uuid.UUID{org.ID, assistantHook.ID, personHook.ID}) {
		t.Errorf("ada's direct conversation's: %v", got)
	}
	got := must(s.Hooks.Hook(ctx, trust.ID))(t)
	if got.Action != hooks.ActionTrust || got.Trust.Level != runs.LevelTool || got.Trust.ExpiresAt != nil {
		t.Errorf("a trust rule: %+v", got)
	}
}

func trustPolicy(t *testing.T, s Stores) {
	ctx := t.Context()
	got := must(s.Hooks.Policy(ctx))(t)
	def := hooks.DefaultPolicy()
	if got.Blanket != def.Blanket || got.CallsPerHour != def.CallsPerHour || got.ExternalPerHour != def.ExternalPerHour || got.RuleDays != def.RuleDays {
		t.Errorf("the default: %+v", got)
	}
	p := hooks.Policy{
		MaxLevels: map[string]runs.Level{"mail": runs.LevelTarget}, InternalMailOnly: true, InternalDomains: []string{"example.com"},
		RuleDays: 30, CallsPerHour: 5, ExternalPerHour: 2, Unattended: true, UpdatedBy: uuid.NewV7(), UpdatedAt: at(1),
	}
	for _, set := range []hooks.Policy{hooks.DefaultPolicy(), p} {
		set.UpdatedBy, set.UpdatedAt = p.UpdatedBy, p.UpdatedAt
		if err := s.Hooks.SetPolicy(ctx, set, assistant.Event{Type: assistant.TrustPolicyChanged}); err != nil {
			t.Fatal(err)
		}
	}
	got = must(s.Hooks.Policy(ctx))(t)
	if got.MaxLevels["mail"] != runs.LevelTarget || len(got.MaxLevels) != 1 || got.Blanket || !got.Unattended ||
		!got.InternalMailOnly || !slices.Equal(got.InternalDomains, p.InternalDomains) ||
		got.RuleDays != 30 || got.CallsPerHour != 5 || got.ExternalPerHour != 2 || got.UpdatedBy != p.UpdatedBy || !got.UpdatedAt.Equal(at(1)) {
		t.Errorf("set: %+v", got)
	}
}

func trustUses(t *testing.T, s Stores) {
	ctx := t.Context()
	rule := hook(hooks.ScopePerson, uuid.NewV7(), "trusted", 1)
	rule.Action, rule.Trust = hooks.ActionTrust, hooks.Trust{Level: runs.LevelTool}
	insertHook(t, s, rule)
	caps := runs.Caps{Calls: 2, External: 3}
	use := func(minute, external int) (bool, runs.Caps) {
		t.Helper()
		return must2(s.TrustUses.UseWithin(ctx, rule.ID, at(minute), external, caps))(t)
	}
	if ok, used := use(1, 2); !ok || used != (runs.Caps{}) {
		t.Errorf("the first use: %v, %+v", ok, used)
	}
	if ok, used := use(2, 2); ok || used != (runs.Caps{Calls: 1, External: 2}) {
		t.Errorf("past the outside recipients: %v, %+v", ok, used)
	}
	if ok, _ := use(3, 1); !ok {
		t.Error("the second call")
	}
	if ok, used := use(4, 0); ok || used.Calls != 2 {
		t.Errorf("a third call within the hour: %v, %+v", ok, used)
	}
	if ok, used := use(62, 0); !ok || used.Calls != 1 {
		t.Errorf("an hour after the first: %v, %+v", ok, used)
	}
	if ok, used := must2(s.TrustUses.Within(ctx, rule.ID, at(63), 0, caps))(t); !ok || used.Calls != 1 {
		t.Errorf("within: %v, %+v", ok, used)
	}
	if ok, _ := must2(s.TrustUses.Within(ctx, rule.ID, at(63), 4, caps))(t); ok {
		t.Error("within past the outside recipients")
	}
	if ok, used := use(64, 0); !ok || used.Calls != 1 {
		t.Errorf("a read recorded a use: %v, %+v", ok, used)
	}
}
