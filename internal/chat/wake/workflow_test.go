// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wake_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
)

// A workflow's wake opens its answer once for the workflow's owner, whose
// limits count it, with no key and nobody to tell: no person waits on
// it. Its asking and its kind go together, and it names its owner and no
// message.
func TestAWorkflowsWakeOpensAnAnswerForItsOwner(t *testing.T) {
	a := chattest.NewAnswers(t)
	run := uuid.NewV7()
	woken := chat.Wake{Kind: chat.WakeWorkflow, ItemID: run, Instruction: "Summarize {{trigger.text}}", Material: map[string]string{"trigger.text": "a message"}}
	req := wake.Request{
		ReplyID: uuid.NewV7(), AssistantID: a.Other, For: a.AdaID, KeyID: uuid.NewV7(), ChannelID: a.General,
		Asked: chat.AskedByWorkflow, Wake: woken,
	}
	for range 2 {
		if err := a.Wakes.WakeAssistant(t.Context(), req); err != nil {
			t.Fatalf("wake: %v", err)
		}
	}
	jobs := a.Store.Jobs()
	if len(jobs) != 1 || jobs[0].ReplyID != req.ReplyID || jobs[0].RequestedBy != a.AdaID || jobs[0].KeyID != (uuid.UUID{}) ||
		jobs[0].Asked != chat.AskedByWorkflow || jobs[0].Wake == nil || jobs[0].Wake.ItemID != run || jobs[0].Wake.Material["trigger.text"] != "a message" {
		t.Fatalf("jobs = %+v, want one for the owner without a key", jobs)
	}
	reply, err := a.Service.Message(a.Ada, req.ReplyID)
	if err != nil || reply.Answer.State != chat.AnswerQueued || reply.Answer.For != (uuid.UUID{}) {
		t.Fatalf("reply = %+v (%v)", reply.Answer, err)
	}
	m, err := a.Messages.Post(a.Ada, a.General, chat.NewMessage{Markdown: "x"})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []wake.Request{
		{ReplyID: uuid.NewV7(), AssistantID: a.Other, For: a.AdaID, ChannelID: a.General, Asked: chat.AskedByMention, Wake: woken},
		{ReplyID: uuid.NewV7(), AssistantID: a.Other, For: a.AdaID, ChannelID: a.General, Asked: chat.AskedByWorkflow, Wake: chat.Wake{Kind: chat.WakeFollowUp}},
		{ReplyID: uuid.NewV7(), AssistantID: a.Other, ChannelID: a.General, Asked: chat.AskedByWorkflow, Wake: woken},
		{ReplyID: uuid.NewV7(), AssistantID: a.Other, For: a.AdaID, ChannelID: a.General, MessageID: m.ID, Asked: chat.AskedByWorkflow, Wake: woken},
	} {
		if err := a.Wakes.WakeAssistant(t.Context(), bad); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%+v: %v, want ErrInvalidInput", bad, err)
		}
	}
}
