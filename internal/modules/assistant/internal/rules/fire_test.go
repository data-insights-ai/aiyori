// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rules_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/rules"
)

const alertInstruction = "Summarize the alert and name who is on call."

func TestAMessageRuleStartsItsAssistantOnAMatchingMessageOnly(t *testing.T) {
	h := newHarness(t)
	w := h.world()
	rule := h.create(w.owner, rules.Rule{
		ChannelID: w.channel.ID, AssistantID: w.botID, Name: "alerts", Kind: rules.KindMessage,
		Words: []string{"Alert"}, Instruction: alertInstruction,
	})
	for _, text := range []string{"all good here", "alerting is a word of its own", "the alerts page"} {
		h.posted(h.post(w.member, w.channel.ID, text))
	}
	if jobs := h.ruleJobs(); len(jobs) != 0 {
		t.Fatalf("messages without the word started %d runs", len(jobs))
	}
	m := h.post(w.member, w.channel.ID, "ALERT: the disk is full")
	h.posted(m)
	jobs := h.ruleJobs()
	if len(jobs) != 1 {
		t.Fatalf("a matching message started %d runs, want 1", len(jobs))
	}
	j := jobs[0]
	if j.AssistantID != w.botID || j.MessageID != m.ID || j.ThreadRootID != m.ID || j.RequestedBy != w.botID ||
		j.Wake == nil || j.Wake.Kind != wakes.WakeEventRule || j.Wake.ItemID != rule.ID || j.Wake.Instruction != alertInstruction {
		t.Errorf("the rule's job: %+v %+v", j, j.Wake)
	}
	reply, err := h.chats.Message(w.member, j.ReplyID)
	if err != nil || reply.Answer.EventRule != rule.ID || reply.Answer.State != chat.AnswerQueued || reply.Answer.For != (uuid.UUID{}) {
		t.Errorf("the answer names its rule and nobody it is for: %+v %v", reply.Answer, err)
	}
}

func TestARuleNeverLoopsOnAnAssistantsMessage(t *testing.T) {
	h := newHarness(t)
	w := h.world()
	h.create(w.owner, rules.Rule{
		ChannelID: w.channel.ID, AssistantID: w.botID, Name: "alerts", Kind: rules.KindMessage,
		Words: []string{"alert"}, Instruction: alertInstruction,
	})
	m := h.post(w.member, w.channel.ID, "alert: the queue is stuck")
	h.posted(m)
	// The relay hands the same message again, and the answer the rule
	// opened, which is the assistant's own message.
	h.posted(m)
	jobs := h.ruleJobs()
	if len(jobs) != 1 {
		t.Fatalf("a message handed twice started %d runs, want 1", len(jobs))
	}
	reply, err := h.chats.Message(w.bot, jobs[0].ReplyID)
	if err != nil {
		t.Fatal(err)
	}
	h.posted(reply)
	// The assistant writes the word itself, in the thread and the channel.
	h.posted(h.post(w.bot, w.channel.ID, "alert resolved"))
	if n := len(h.ruleJobs()); n != 1 {
		t.Errorf("the assistant's own messages started %d more runs", n-1)
	}
	// A mention of the assistant is answered as one, not by the rule.
	mention := h.post(w.member, w.channel.ID, "<@"+w.botID.String()+"> alert again?")
	h.posted(mention)
	if n := len(h.ruleJobs()); n != 1 {
		t.Errorf("a mention also started the rule")
	}
}

// A mention of the assistant in code asks nobody (mentions.IDs), so
// the rule answers the message.
func TestAMentionInCodeLeavesTheMessageToTheRule(t *testing.T) {
	h := newHarness(t)
	w := h.world()
	h.create(w.owner, rules.Rule{
		ChannelID: w.channel.ID, AssistantID: w.botID, Name: "alerts", Kind: rules.KindMessage,
		Words: []string{"alert"}, Instruction: alertInstruction,
	})
	h.posted(h.post(w.member, w.channel.ID, "`<@"+w.botID.String()+">` alert again?"))
	if n := len(h.ruleJobs()); n != 1 {
		t.Errorf("a mention in code started %d runs, want 1", n)
	}
}

func TestRulesStopAtTheChannelsRunsOfTheHour(t *testing.T) {
	h := newHarness(t)
	w := h.world()
	h.create(w.owner, rules.Rule{
		ChannelID: w.channel.ID, AssistantID: w.botID, Name: "anything from them", Kind: rules.KindMessage,
		SenderID: w.memberID, Instruction: "Thank them.",
	})
	// A burst opens no more answers than the hour allows (2 here), not
	// one per message that later fails as rateLimited.
	for range 5 {
		h.posted(h.post(w.member, w.channel.ID, "hello"))
	}
	if n := len(h.ruleJobs()); n != 2 {
		t.Errorf("a burst of 5 opened %d answers, want the cap of 2", n)
	}
	h.now = h.now.Add(time.Hour + time.Minute)
	h.followUps() // prunes the hour that passed
	h.posted(h.post(w.member, w.channel.ID, "hello again"))
	if n := len(h.ruleJobs()); n != 3 {
		t.Errorf("an hour later the rules opened %d answers in all, want 3", n)
	}
}

func TestAPausedRuleOrOneWhoseAssistantLeftFiresNothing(t *testing.T) {
	h := newHarness(t)
	w := h.world()
	rule := h.create(w.owner, rules.Rule{
		ChannelID: w.channel.ID, AssistantID: w.botID, Name: "files", Kind: rules.KindFile, Instruction: "Describe the file.",
	})
	paused := true
	rule, err := h.service.Update(w.owner, rule.ID, rules.Change{Version: rule.UpdatedAt, Paused: &paused})
	if err != nil || !rule.Paused {
		t.Fatalf("pause: %+v %v", rule, err)
	}
	h.create(w.owner, rules.Rule{
		ChannelID: w.channel.ID, AssistantID: w.botID, Name: "words", Kind: rules.KindMessage, Words: []string{"deploy"},
		Instruction: "Note the deploy.",
	})
	if err := h.chatParts.RemoveMember(w.owner, w.channel.ID, w.botID); err != nil {
		t.Fatal(err)
	}
	h.posted(h.post(w.member, w.channel.ID, "deploy done"))
	if n := len(h.ruleJobs()); n != 0 {
		t.Errorf("a paused rule or an assistant no longer a member started %d runs", n)
	}
}

func TestAMemberRuleWelcomesAPersonOnce(t *testing.T) {
	h := newHarness(t)
	w := h.world()
	rule := h.create(w.owner, rules.Rule{
		ChannelID: w.channel.ID, AssistantID: w.botID, Name: "welcome", Kind: rules.KindMember, Instruction: "Welcome them.",
	})
	_, other := h.assistant()
	for range 2 {
		for _, id := range []uuid.UUID{w.memberID, other} {
			if err := h.service.MemberAdded(t.Context(), w.channel.ID, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	jobs := h.ruleJobs()
	if len(jobs) != 1 {
		t.Fatalf("a person who joined started %d runs, want 1 (an assistant none)", len(jobs))
	}
	if j := jobs[0]; j.Wake.Subject != w.memberID || j.Wake.ItemID != rule.ID || j.ThreadRootID != (uuid.UUID{}) || j.MessageID != (uuid.UUID{}) {
		t.Errorf("the welcome's job: %+v %+v", j, j.Wake)
	}
}
