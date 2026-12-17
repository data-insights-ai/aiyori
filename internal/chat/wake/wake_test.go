// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wake_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
)

func TestAWakeOpensAQueuedAnswerOnceWithoutAMessageThatAsked(t *testing.T) {
	a := assistants.NewAnswers(t)
	root, err := a.Messages.Post(a.Ada, a.General, chat.NewMessage{Markdown: "check back"})
	if err != nil {
		t.Fatal(err)
	}
	// The other assistant is no member: the answer opens all the same, and
	// the answerer closes it with noAccess, so the thread says why.
	req := wake.Request{
		ReplyID: uuid.NewV7(), AssistantID: a.Other, For: a.AdaID, ChannelID: a.General, ThreadRootID: root.ID,
		Asked: chat.AskedByMention, Wake: wakes.Wake{Kind: wakes.WakeFollowUp, ItemID: uuid.NewV7(), Instruction: "look again"},
	}
	for range 2 {
		if err := a.Wakes.WakeAssistant(t.Context(), req); err != nil {
			t.Fatalf("wake: %v", err)
		}
	}
	jobs := a.Store.Jobs()
	if len(jobs) != 1 || jobs[0].ReplyID != req.ReplyID || jobs[0].Wake == nil || jobs[0].Wake.Instruction != "look again" || jobs[0].MessageID != (uuid.UUID{}) {
		t.Fatalf("jobs = %+v, want one for the wake", jobs)
	}
	reply, err := a.Service.Message(a.Ada, req.ReplyID)
	if err != nil || reply.Answer.State != chat.AnswerQueued || reply.Answer.For != a.AdaID || reply.ThreadRootID != root.ID {
		t.Fatalf("reply = %+v (%v)", reply, err)
	}
	if err := a.Messages.Delete(a.Ada, root.ID); err != nil {
		t.Fatal(err)
	}
	req.ReplyID = uuid.NewV7()
	if err := a.Wakes.WakeAssistant(t.Context(), req); !errors.Is(err, chat.ErrNotFound) {
		t.Fatalf("a deleted thread: %v, want ErrNotFound", err)
	}
}

// A long job's answer opens beside the open answer whose run started it,
// for a member assistant only, and none beside an answer held for its
// person, whose run read their own data.
func TestATaskAnswerOpensForAMemberAssistantOnly(t *testing.T) {
	a := assistants.NewAnswers(t)
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" convert the report", uuid.UUID{})
	run := a.Store.Jobs()[0].ReplyID
	reply, err := a.Wakes.OpenTaskAnswer(a.As(a.Bot), run, a.General, uuid.UUID{}, a.AdaID)
	if err != nil || reply.Answer.State != chat.AnswerWriting || reply.Answer.For != a.AdaID {
		t.Fatalf("open = %+v (%v)", reply, err)
	}
	if err := a.Writing.WriteAnswer(a.As(a.Bot), reply.ID, "half done", chat.Answer{State: chat.AnswerWriting}); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := a.Wakes.OpenTaskAnswer(a.As(a.Other), run, a.General, uuid.UUID{}, a.AdaID); !errors.Is(err, chat.ErrForbidden) {
		t.Fatalf("no member: %v, want ErrForbidden", err)
	}
	if err := a.Writing.HoldAnswer(t.Context(), run, a.AdaID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Wakes.OpenTaskAnswer(a.As(a.Bot), run, a.General, uuid.UUID{}, a.AdaID); !errors.Is(err, chat.ErrAnswerHeld) {
		t.Fatalf("beside a held answer: %v, want ErrAnswerHeld", err)
	}
	if jobs := a.Store.Jobs(); len(jobs) != 0 {
		t.Fatalf("a task answer enqueued %+v", jobs)
	}
}

// An event rule's wake answers the message it matched once, as a message
// asks each assistant once, also with new reply ids; no person asked, so
// the assistant is its requester and nobody its For. Its asking and its
// kind go together.
func TestAnEventRulesWakeAnswersItsMessageOnce(t *testing.T) {
	a := assistants.NewAnswers(t)
	m, err := a.Messages.Post(a.Ada, a.General, chat.NewMessage{Markdown: "alert"})
	if err != nil {
		t.Fatal(err)
	}
	rule := uuid.NewV7()
	woken := wakes.Wake{Kind: wakes.WakeEventRule, ItemID: rule, Instruction: "Summarize."}
	for range 2 {
		req := wake.Request{
			ReplyID: uuid.NewV7(), AssistantID: a.Other, ChannelID: a.General, ThreadRootID: m.ID, MessageID: m.ID,
			Asked: chat.AskedByEventRule, Wake: woken,
		}
		if err := a.Wakes.WakeAssistant(t.Context(), req); err != nil {
			t.Fatalf("wake: %v", err)
		}
	}
	jobs := a.Store.Jobs()
	if len(jobs) != 1 || jobs[0].RequestedBy != a.Other || jobs[0].MessageID != m.ID || jobs[0].Asked != chat.AskedByEventRule {
		t.Fatalf("jobs = %+v, want one", jobs)
	}
	reply, err := a.Service.Message(a.Ada, jobs[0].ReplyID)
	if err != nil || reply.Answer.EventRule != rule || reply.Answer.To != m.ID || reply.Answer.For != (uuid.UUID{}) {
		t.Fatalf("reply = %+v (%v)", reply.Answer, err)
	}
	for _, bad := range []wake.Request{
		{ReplyID: uuid.NewV7(), AssistantID: a.Other, ChannelID: a.General, Asked: chat.AskedByMention, Wake: woken},
		{ReplyID: uuid.NewV7(), AssistantID: a.Other, ChannelID: a.General, Asked: chat.AskedByEventRule, Wake: wakes.Wake{Kind: wakes.WakeFollowUp}},
		{ReplyID: uuid.NewV7(), AssistantID: a.Other, ChannelID: a.General, MessageID: m.ID, Asked: chat.AskedByMention, Wake: wakes.Wake{Kind: wakes.WakeFollowUp}},
	} {
		if err := a.Wakes.WakeAssistant(t.Context(), bad); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%+v: %v, want ErrInvalidInput", bad, err)
		}
	}
}
