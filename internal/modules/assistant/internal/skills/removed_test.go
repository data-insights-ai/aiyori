// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
)

// A removed connector's skills go in every scope, heard without a caller:
// each tells the admins and whoever manages its scope, found without a
// caller, and one whose channel or assistant is gone tells the admins
// alone; nothing it cannot tell keeps a skill.
func TestARemovedConnectorsSkillsGoInEveryScopeWithoutACaller(t *testing.T) {
	f := newFixture()
	gone, person, goneChannel, goneAssistant := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	admin, owner := chat.UserTopic(f.adminID), chat.UserTopic(f.ownerID)
	want := map[string][]string{}
	for name, s := range map[string]struct {
		scope  skills.Scope
		owner  uuid.UUID
		topics []string
	}{
		"org":            {skills.ScopeOrganization, uuid.UUID{}, []string{admin}},
		"channel":        {skills.ScopeChannel, f.general, sorted(admin, owner)},
		"person":         {skills.ScopePerson, person, sorted(admin, chat.UserTopic(person))},
		"assistant":      {skills.ScopeAssistant, f.assistID, sorted(admin, owner)},
		"gone-channel":   {skills.ScopeChannel, goneChannel, []string{admin}},
		"gone-assistant": {skills.ScopeAssistant, goneAssistant, []string{admin}},
	} {
		skill := skills.Skill{
			ID: uuid.NewV7(), Scope: s.scope, OwnerID: s.owner, Name: name, Source: &skills.Source{ConnectorID: gone, URI: "skill://a/" + name + "/SKILL.md"},
		}
		if err := f.store.InsertSkill(t.Context(), skill, nil, assistant.Event{}); err != nil {
			t.Fatal(err)
		}
		want[skill.ID.String()] = s.topics
	}
	before := len(f.store.Events())
	if err := f.service.RemoveImportedBy(context.Background(), gone); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []skills.Scope{skills.ScopeOrganization, skills.ScopeChannel, skills.ScopePerson, skills.ScopeAssistant} {
		if left, err := f.store.Skills(t.Context(), scope, nil); err != nil || len(left) != 0 {
			t.Errorf("%s skills left %+v, %v", scope, left, err)
		}
	}
	told := f.store.Events()[before:]
	if len(told) != len(want) {
		t.Fatalf("told %+v", told)
	}
	for _, ev := range told {
		if !slices.Equal(ev.Topics, want[ev.ID.String()]) {
			t.Errorf("skill %s (%s) told %v, want %v", ev.ID, ev.Scope, ev.Topics, want[ev.ID.String()])
		}
	}
}

func sorted(topics ...string) []string {
	slices.Sort(topics)
	return topics
}
