// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
)

// The reply of an agent asked where it is no member carries the grant
// its call was admitted with, for every reader ("read: …", ADR 0040): an
// outside agent's as it answers, an assistant's as its answer opens. A
// member's reply carries none.
func TestAReplyWithoutMembershipCarriesItsGrant(t *testing.T) {
	a := assistants.NewAnswers(t)
	agent := uuid.NewV7()
	a.Accounts.Accounts[agent], a.Accounts.Services[agent] = true, true
	a.Invocations.External = &chat.Grant{Reach: chat.ReachThread, Documents: true}
	asked := a.Post(t, a.Ada, a.Design, chattest.Mention(agent)+" look", uuid.UUID{})
	reply := a.Invocations.Calls[0].ReplyID
	if _, err := a.Messages.Post(a.As(agent), a.Design, chat.NewMessage{ID: reply, Markdown: "done"}); err != nil {
		t.Fatal(err)
	}
	outside, err := a.Service.Message(a.Ada, reply)
	if err != nil || outside.ReadGrant != (chat.Grant{Reach: chat.ReachThread, Documents: true}) {
		t.Errorf("an outside agent's answer: %+v, %v", outside.ReadGrant, err)
	}
	direct, err := a.Channels.OpenDirect(a.Ada, []uuid.UUID{a.BobID})
	if err != nil {
		t.Fatal(err)
	}
	hosted := a.Post(t, a.Ada, direct.ID, chattest.Mention(a.Other)+" sum up", uuid.UUID{})
	got, err := a.Service.Message(a.Bob, hosted.Answers[0])
	if err != nil || got.ReadGrant != (chat.Grant{Reach: chat.ReachConversation}) {
		t.Errorf("an assistant's answer in a direct conversation: %+v, %v", got.ReadGrant, err)
	}
	member := a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot), uuid.UUID{})
	got, err = a.Service.Message(a.Ada, member.Answers[0])
	if err != nil || got.ReadGrant != (chat.Grant{}) {
		t.Errorf("a member's answer: %+v, %v", got.ReadGrant, err)
	}
	if asked.ReadGrant != (chat.Grant{}) {
		t.Errorf("the asking message: %+v", asked.ReadGrant)
	}
}

// A wake's reply where the assistant is no member carries its grant too.
func TestAWakesReplyWithoutMembershipCarriesItsGrant(t *testing.T) {
	a := assistants.NewAnswers(t)
	direct, err := a.Channels.OpenDirect(a.Ada, []uuid.UUID{a.BobID})
	if err != nil {
		t.Fatal(err)
	}
	reply := uuid.NewV7()
	err = a.Wakes.WakeAssistant(t.Context(), wake.Request{
		ReplyID: reply, AssistantID: a.Other, For: a.AdaID, ChannelID: direct.ID, Asked: chat.AskedByMention,
		Wake: wakes.Wake{Kind: wakes.WakeFollowUp, ItemID: uuid.NewV7(), Instruction: "Look again."},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.Service.Message(a.Ada, reply)
	if err != nil || got.ReadGrant.Reach != chat.ReachConversation {
		t.Errorf("the wake's reply: %+v, %v", got.ReadGrant, err)
	}
}
