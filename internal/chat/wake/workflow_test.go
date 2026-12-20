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

// A workflow's wake opens its answer once for the workflow's owner, whose
// limits count it, with no key and nobody to tell: no person waits on
// it. Its asking and its kind go together, and it names its owner and no
// message, and the channel that pays.
func TestAWorkflowsWakeOpensAnAnswerForItsOwner(t *testing.T) {
	a := assistants.NewAnswers(t)
	run := uuid.NewV7()
	woken := wakes.Wake{
		Kind: wakes.WakeWorkflow, ItemID: run, Instruction: "Summarize {{trigger.person}}", Material: map[string]string{"trigger.person": "p"},
		BilledChannelID: a.General,
	}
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
		jobs[0].Asked != chat.AskedByWorkflow || jobs[0].Wake == nil || jobs[0].Wake.ItemID != run ||
		jobs[0].Wake.Material["trigger.person"] != "p" || jobs[0].Wake.BilledChannelID != a.General {
		t.Fatalf("jobs = %+v, want one for the owner without a key", jobs)
	}
	reply, err := a.Service.Message(a.Ada, req.ReplyID)
	if err != nil || reply.Answer.State != chat.AnswerQueued || reply.Answer.For != (uuid.UUID{}) {
		t.Fatalf("reply = %+v (%v)", reply.Answer, err)
	}
	unbilled := woken
	unbilled.BilledChannelID = uuid.UUID{}
	m, err := a.Messages.Post(a.Ada, a.General, chat.NewMessage{Markdown: "x"})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []wake.Request{
		{ReplyID: uuid.NewV7(), AssistantID: a.Other, For: a.AdaID, ChannelID: a.General, Asked: chat.AskedByMention, Wake: woken},
		{ReplyID: uuid.NewV7(), AssistantID: a.Other, For: a.AdaID, ChannelID: a.General, Asked: chat.AskedByWorkflow, Wake: wakes.Wake{Kind: wakes.WakeFollowUp}},
		{ReplyID: uuid.NewV7(), AssistantID: a.Other, ChannelID: a.General, Asked: chat.AskedByWorkflow, Wake: woken},
		{ReplyID: uuid.NewV7(), AssistantID: a.Other, For: a.AdaID, ChannelID: a.General, Asked: chat.AskedByWorkflow, Wake: unbilled},
		{ReplyID: uuid.NewV7(), AssistantID: a.Other, For: a.AdaID, ChannelID: a.General, MessageID: m.ID, Asked: chat.AskedByWorkflow, Wake: woken},
	} {
		if err := a.Wakes.WakeAssistant(t.Context(), bad); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%+v: %v, want ErrInvalidInput", bad, err)
		}
	}
}

// A wake no person asked (a workspace workflow's step) is only for a
// workflow's own account, a service account, without a key: it counts in
// no person's hour, so a person's wake may not claim it.
func TestAnUnownedWakeIsForAWorkflowsAccountAlone(t *testing.T) {
	a := assistants.NewAnswers(t)
	account := uuid.NewV7()
	a.Accounts.Accounts[account], a.Accounts.Services[account] = true, true
	woken := wakes.Wake{Kind: wakes.WakeWorkflow, ItemID: uuid.NewV7(), Instruction: "x", BilledChannelID: a.General, Unowned: true}
	req := func(forID, key uuid.UUID) wake.Request {
		return wake.Request{
			ReplyID: uuid.NewV7(), AssistantID: a.Other, For: forID, KeyID: key, ChannelID: a.General,
			Asked: chat.AskedByWorkflow, Wake: woken,
		}
	}
	for name, bad := range map[string]wake.Request{
		"a person's":      req(a.AdaID, uuid.UUID{}),
		"an assistant's":  req(a.Bot, uuid.UUID{}),
		"with a key":      req(account, uuid.NewV7()),
		"an unknown id's": req(uuid.NewV7(), uuid.UUID{}),
	} {
		if err := a.Wakes.WakeAssistant(t.Context(), bad); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v, want ErrInvalidInput", name, err)
		}
	}
	if err := a.Wakes.WakeAssistant(t.Context(), req(account, uuid.UUID{})); err != nil {
		t.Errorf("the workflow's account: %v", err)
	}
}

// A workflow's answer that its step stopped waiting for is canceled by
// the module for its run, by the workflow's owner, and stopped where it
// runs; another run's answer and a person's are not the module's to
// cancel, and a closed one stays as it is.
func TestAWorkflowsAnswerIsCanceledByItsModule(t *testing.T) {
	a := assistants.NewAnswers(t)
	req := wake.Request{
		ReplyID: uuid.NewV7(), AssistantID: a.Bot, For: a.AdaID, ChannelID: a.General, Asked: chat.AskedByWorkflow,
		Wake: wakes.Wake{Kind: wakes.WakeWorkflow, ItemID: uuid.NewV7(), Instruction: "x", BilledChannelID: a.General},
	}
	if err := a.Wakes.WakeAssistant(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Writing.CancelAnswer(t.Context(), req.ReplyID, uuid.NewV7(), a.AdaID); !errors.Is(err, chat.ErrForbidden) {
		t.Fatalf("another run's cancel: %v", err)
	}
	canceled, err := a.Writing.CancelAnswer(t.Context(), req.ReplyID, req.Wake.ItemID, a.AdaID)
	if err != nil || canceled.AuthorID != a.Bot || canceled.ChannelID != a.General {
		t.Fatalf("cancel: %+v, %v", canceled, err)
	}
	reply, err := a.Service.Message(a.Ada, req.ReplyID)
	if err != nil || reply.Answer.State != chat.AnswerFailed || reply.Answer.Problem != chat.ProblemCanceled || reply.Answer.WorkflowRun != req.Wake.ItemID {
		t.Fatalf("reply %+v (%v)", reply.Answer, err)
	}
	if stops := a.Store.Stops(); len(stops) != 1 || stops[0].ReplyID != req.ReplyID {
		t.Errorf("stops %+v", stops)
	}
	if _, err := a.Writing.CancelAnswer(t.Context(), req.ReplyID, req.Wake.ItemID, a.AdaID); !errors.Is(err, chat.ErrAnswerClosed) {
		t.Errorf("a closed answer: %v", err)
	}
	a.Post(t, a.Ada, a.General, chattest.Mention(a.Bot)+" hi", uuid.UUID{})
	asked := a.Store.Jobs()
	if _, err := a.Writing.CancelAnswer(t.Context(), asked[len(asked)-1].ReplyID, uuid.UUID{}, a.AdaID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("a person's answer: %v", err)
	}
}

// A person's own workflow's wake names no channel that pays: its owner's
// personal side does. It names none, and is its owner's, never unowned.
func TestAPersonsOwnWorkflowsWakeIsPaidByThem(t *testing.T) {
	a := assistants.NewAnswers(t)
	own := wakes.Wake{Kind: wakes.WakeWorkflow, ItemID: uuid.NewV7(), Instruction: "x", Personal: true}
	req := func(w wakes.Wake) wake.Request {
		return wake.Request{ReplyID: uuid.NewV7(), AssistantID: a.Other, For: a.AdaID, ChannelID: a.General, Asked: chat.AskedByWorkflow, Wake: w}
	}
	if err := a.Wakes.WakeAssistant(t.Context(), req(own)); err != nil {
		t.Fatalf("a person's own: %v", err)
	}
	billed, unowned := own, own
	billed.BilledChannelID, unowned.Unowned = a.General, true
	for _, bad := range []wakes.Wake{billed, unowned} {
		if err := a.Wakes.WakeAssistant(t.Context(), req(bad)); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%+v: %v, want ErrInvalidInput", bad, err)
		}
	}
}
