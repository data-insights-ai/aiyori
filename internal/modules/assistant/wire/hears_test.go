// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// The module hears only events the core or the connectors module writes;
// a member.added that names no one (a channel's members restored) fires
// no rule, and a payload that is no event fails, so River tries it again.
func TestTheModuleHearsTheCoresEventsByTheirIDs(t *testing.T) {
	t.Parallel()
	hears := apiParts{}.hears(module.Core{})
	known := module.CoreEvents()
	known[connectors.Removed] = identity.ServerTopic
	for name := range hears {
		if _, ok := known[name]; !ok {
			t.Errorf("hears %s, which no core or needed module writes", name)
		}
	}
	added := hears[module.CoreEvent(chat.MemberAdded)]
	if err := added(t.Context(), []byte(`{"type":"member.added","channelId":"`+uuid.NewV7().String()+`"}`)); err != nil {
		t.Errorf("a restore without a member: %v", err)
	}
	if err := added(t.Context(), []byte(`not json`)); err == nil {
		t.Error("a payload that is no event was taken")
	}
}

// A connector that went takes the skills it imported with it, and no
// other skill; each removed one tells its scope's audience, once.
func TestARemovedConnectorsSkillsGoWithIt(t *testing.T) {
	t.Parallel()
	store := assistanttest.NewSkills()
	gone, kept := uuid.NewV7(), uuid.NewV7()
	imported := uuid.NewV7()
	for _, s := range []skills.Skill{
		{ID: imported, Scope: skills.ScopeOrganization, Name: "imported", Source: &skills.Source{ConnectorID: gone, URI: "skill://a/imported/SKILL.md"}},
		{ID: uuid.NewV7(), Scope: skills.ScopeOrganization, Name: "other", Source: &skills.Source{ConnectorID: kept, URI: "skill://b/other/SKILL.md"}},
		{ID: uuid.NewV7(), Scope: skills.ScopeOrganization, Name: "uploaded"},
	} {
		if err := store.InsertSkill(t.Context(), s, nil, assistant.Event{}); err != nil {
			t.Fatal(err)
		}
	}
	admin := uuid.NewV7()
	before := len(store.Events())
	hear := apiParts{skills: skills.NewService(skills.Ports{Store: store, Admins: admins{admin}})}.hears(module.Core{})[connectors.Removed]
	payload, err := connectors.RemovedPayload(gone)
	if err != nil {
		t.Fatal(err)
	}
	// The outbox delivers at least once: hearing it again removes nothing
	// more and fails nothing.
	for range 2 {
		if err := hear(t.Context(), payload); err != nil {
			t.Fatal(err)
		}
	}
	left, err := store.Skills(t.Context(), skills.ScopeOrganization, nil)
	if err != nil || len(left) != 2 || left[0].Name == "imported" || left[1].Name == "imported" {
		t.Errorf("left %+v: %v", left, err)
	}
	told := store.Events()[before:]
	if len(told) != 1 || told[0].Type != assistant.SkillUpdated || told[0].ID != imported || !slices.Equal(told[0].Topics, []string{chat.UserTopic(admin)}) {
		t.Errorf("told %+v", told)
	}
	if err := hear(t.Context(), []byte(`{"type":"connector.removed"}`)); err == nil {
		t.Error("a removal without a connector was taken")
	}
}

// admins are the admins skills' changes tell.
type admins []uuid.UUID

func (a admins) AdminIDs(context.Context) ([]uuid.UUID, error) { return a, nil }
