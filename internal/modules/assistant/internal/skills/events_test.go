// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package skills_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
)

// Every change of a skill tells whoever manages it, by ids only: the
// admins, and the channel's owners, the person or the assistant's owner;
// never a channel's members, who may not read its skills.
func TestEveryChangeTellsWhoeverManagesTheSkill(t *testing.T) {
	f := newFixture()
	admin := chat.UserTopic(f.adminID)
	ch := f.create(t, f.owner, skills.ScopeChannel, f.general, folder("release-notes"))
	mine := f.create(t, f.member, skills.ScopePerson, uuid.Nil(), folder("release-notes"))
	helper := f.create(t, f.owner, skills.ScopeAssistant, f.assistID, folder("release-notes"))
	org := f.create(t, f.admin, skills.ScopeOrganization, uuid.Nil(), folder("release-notes"))
	if _, err := f.service.Approve(f.owner, ch.ID, ch.Digest); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Replace(f.member, mine.ID, folder("release-notes", skills.File{Path: "a.md", Content: []byte("a")})); err != nil {
		t.Fatal(err)
	}
	if err := f.service.Delete(f.owner, helper.ID); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		skill  skills.View
		topics []string
	}{
		{ch, []string{admin, chat.UserTopic(f.ownerID)}},
		{mine, []string{admin, chat.UserTopic(f.memberID)}},
		{helper, []string{admin, chat.UserTopic(f.ownerID)}},
		{org, []string{admin}},
		{ch, []string{admin, chat.UserTopic(f.ownerID)}},
		{mine, []string{admin, chat.UserTopic(f.memberID)}},
		{helper, []string{admin, chat.UserTopic(f.ownerID)}},
	}
	events := f.store.Events()
	if len(events) != len(want) {
		t.Fatalf("%d events: %+v", len(events), events)
	}
	for i, w := range want {
		ev := events[i]
		slices.Sort(w.topics)
		if ev.Type != assistant.SkillUpdated || ev.ID != w.skill.ID || ev.Scope != string(w.skill.Scope) || ev.OwnerID != w.skill.OwnerID ||
			!slices.Equal(ev.Topics, w.topics) {
			t.Errorf("event %d: %+v, want topics %v", i, ev, w.topics)
		}
	}
	payload, err := events[0].Payload()
	if err != nil || string(payload) != `{"ownerId":"`+f.general.String()+`","scope":"channel","skillId":"`+ch.ID.String()+`","type":"skill.updated"}` {
		t.Errorf("payload %s, %v", payload, err)
	}
}
