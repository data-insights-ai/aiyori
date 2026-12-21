// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rules_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/rules"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
)

func TestAFollowUpRemindsOnlyThePersonConcernedOnce(t *testing.T) {
	h := newHarness(t)
	w := h.world()
	h.create(w.owner, rules.Rule{
		ChannelID: w.channel.ID, AssistantID: w.botID, Name: "unanswered", Kind: rules.KindQuestion, AfterMinutes: 60,
	})
	m := h.post(w.owner, w.channel.ID, "Can you check the backups?")
	proposed, err := h.memories.Propose(w.owner, memory.Proposal{ChannelID: w.channel.ID, Entries: []memory.NewEntry{
		{Kind: memory.KindQuestion, Text: "Check the backups", MessageID: m.ID, OwnerID: w.memberID},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.parts.Record.Confirm(w.owner, proposed[0].ID, memory.Change{}); err != nil {
		t.Fatal(err)
	}
	h.followUps()
	if n := h.reminders(w.member); n != 0 {
		t.Fatalf("reminded %d times before the hour passed", n)
	}
	h.now = h.now.Add(61 * time.Minute)
	h.followUps()
	h.followUps()
	if n := h.reminders(w.member); n != 1 {
		t.Errorf("the person asked has %d reminders, want 1", n)
	}
	if n := h.reminders(w.owner); n != 0 {
		t.Errorf("the person who asked has %d reminders", n)
	}
	if len(h.ruleJobs()) != 0 {
		t.Errorf("a follow-up started a run")
	}
}

func TestAFollowUpRemindsNobodyWhoLeftTheChannel(t *testing.T) {
	h := newHarness(t)
	w := h.world()
	h.create(w.owner, rules.Rule{
		ChannelID: w.channel.ID, AssistantID: w.botID, Name: "unanswered", Kind: rules.KindQuestion, AfterMinutes: 60,
	})
	m := h.post(w.owner, w.channel.ID, "Can you check the backups?")
	proposed, err := h.memories.Propose(w.owner, memory.Proposal{ChannelID: w.channel.ID, Entries: []memory.NewEntry{
		{Kind: memory.KindQuestion, Text: "Check the backups of the payroll server", MessageID: m.ID, OwnerID: w.memberID},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.parts.Record.Confirm(w.owner, proposed[0].ID, memory.Change{}); err != nil {
		t.Fatal(err)
	}
	// The message goes, so the entry links none, and its owner leaves.
	if err := h.chatParts.Delete(w.owner, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.memories.ForgetMessage(t.Context(), m.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.chatParts.RemoveMember(w.owner, w.channel.ID, w.memberID); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(61 * time.Minute)
	h.followUps()
	if _, err := h.chatParts.AddMember(w.owner, w.channel.ID, w.memberID); err != nil {
		t.Fatal(err)
	}
	h.followUps()
	if n := h.reminders(w.member); n != 0 {
		t.Errorf("a person who had left the channel got %d reminders of its record", n)
	}
}

func (h *harness) followUps() {
	h.t.Helper()
	if err := h.service.FollowUps(h.t.Context()); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) reminders(ctx context.Context) int {
	h.t.Helper()
	page, err := h.remind.Reminders(ctx, reminders.ReminderQuery{})
	if err != nil {
		h.t.Fatal(err)
	}
	return len(page.Items)
}

func TestErasingAPersonRemovesThemFromTheRules(t *testing.T) {
	h := newHarness(t)
	w := h.world()
	h.create(w.owner, rules.Rule{
		ChannelID: w.channel.ID, AssistantID: w.botID, Name: "from them", Kind: rules.KindMessage, SenderID: w.memberID, Instruction: "Thank them.",
	})
	kept := h.create(w.owner, rules.Rule{
		ChannelID: w.channel.ID, AssistantID: w.botID, Name: "welcome", Kind: rules.KindMember, Instruction: "Welcome them.",
	})
	if mine, _ := h.service.RulesOfPerson(t.Context(), w.ownerID); len(mine) != 2 {
		t.Errorf("the creator's export: %d rules", len(mine))
	}
	if err := h.service.ErasePerson(t.Context(), w.memberID); err != nil {
		t.Fatal(err)
	}
	if err := h.service.ErasePerson(t.Context(), w.ownerID); err != nil {
		t.Fatal(err)
	}
	list := h.rulesOf(w.channel.ID)
	if len(list) != 1 || list[0].ID != kept.ID || list[0].CreatedBy != (uuid.UUID{}) {
		t.Errorf("after erasure: %+v", list)
	}
}

func TestTheExportShowsARuleOfAChannelLeftOnlyAsFarAsItConcernsThePerson(t *testing.T) {
	h := newHarness(t)
	w := h.world()
	h.create(w.owner, rules.Rule{
		ChannelID: w.channel.ID, AssistantID: w.botID, Name: "from them", Kind: rules.KindMessage,
		Words: []string{"deploy"}, SenderID: w.memberID, Instruction: "Check the deploy.",
	})
	if list, _ := h.service.RulesOfPerson(t.Context(), w.memberID); len(list) != 1 || list[0].Instruction == "" {
		t.Fatalf("a member's export: %+v", list)
	}
	if err := h.chatParts.RemoveMember(w.owner, w.channel.ID, w.memberID); err != nil {
		t.Fatal(err)
	}
	list, err := h.service.RulesOfPerson(t.Context(), w.memberID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].SenderID != w.memberID || list[0].Name != "" || len(list[0].Words) != 0 || list[0].Instruction != "" {
		t.Errorf("after leaving: %+v", list)
	}
	if mine, _ := h.service.RulesOfPerson(t.Context(), w.ownerID); len(mine) != 1 || mine[0].Instruction != "Check the deploy." {
		t.Errorf("the owner's export: %+v", mine)
	}
}

func TestAVisitorsErasureDeletesTheRulesOfTheVisit(t *testing.T) {
	h := newHarness(t)
	w := h.world()
	// A demo visitor is an admin here, so it may set the rules of a public
	// channel it did not create, beside those of its own.
	visitor, visitorID := h.person(identity.RoleAdmin)
	general, err := h.chatParts.CreateChannel(w.owner, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	own, err := h.chatParts.CreateChannel(visitor, channels.NewChannel{Name: "visit", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.chatParts.AddMember(w.owner, general.ID, w.botID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.chatParts.AddMember(visitor, own.ID, w.botID); err != nil {
		t.Fatal(err)
	}
	welcome := func(ctx context.Context, channelID uuid.UUID, name string) rules.Rule {
		return h.create(ctx, rules.Rule{ChannelID: channelID, AssistantID: w.botID, Name: name, Kind: rules.KindMember, Instruction: "Hi."})
	}
	welcome(visitor, general.ID, "theirs")
	admin, _ := h.person(identity.RoleAdmin)
	welcome(admin, own.ID, "an admin's in the visit")
	welcome(visitor, general.ID, "theirs again") // general, the visit, general: out of the order of the channels' ids
	kept := welcome(w.owner, general.ID, "the owner's")
	before := len(h.store.Events)
	for range 2 { // it may run again
		if err := h.service.EraseVisitor(t.Context(), visitorID, []uuid.UUID{own.ID}); err != nil {
			t.Fatal(err)
		}
	}
	if list := h.rulesOf(general.ID); len(list) != 1 || list[0].ID != kept.ID {
		t.Errorf("a channel the visitor only set a rule in keeps %+v, want only the owner's rule", list)
	}
	if list := h.rulesOf(own.ID); len(list) != 0 {
		t.Errorf("the visitor's channel keeps %+v", list)
	}
	// Each channel is told once, the channels in the order of their ids:
	// each telling holds the channel's position until the commit (ADR 0032).
	told := h.store.Events[before:]
	if len(told) != 2 || told[0].OwnerID.Compare(told[1].OwnerID) >= 0 {
		t.Errorf("told %+v, want each of the two channels once, in the order of their ids", told)
	}
}
