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

// The answer to a message a workflow's run posted is an effect of that
// run, however the assistant came to answer it: named in it, asked again
// later, as the channel's observer or by an event rule. A person's own
// message asks as nobody's effect.
func TestAnAnswerNamesTheRunThatPostedItsMessage(t *testing.T) {
	a := assistants.NewAnswers(t)
	run := chat.WorkflowRun{WorkflowID: uuid.NewV7(), ID: uuid.NewV7(), Depth: 2}
	post := func(text string, by chat.WorkflowRun) chat.MessageView {
		t.Helper()
		in := chat.NewMessage{Markdown: text, Run: by}
		if by.ID != (uuid.UUID{}) {
			in.Automation = &chat.Automation{WorkflowID: by.WorkflowID, Name: "Summary", RunDepth: by.Depth}
		}
		m, err := a.Messages.Post(a.Ada, a.General, in)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	// answered checks the one answer opened since: its job's run, and the
	// run its reply keeps.
	answered := func(how string, job, reply chat.WorkflowRun) {
		t.Helper()
		jobs := a.Store.Jobs()
		if len(jobs) != 1 || jobs[0].Run != job {
			t.Fatalf("%s: jobs %+v, want one of %+v", how, jobs, job)
		}
		m, err := a.Service.Message(a.Ada, jobs[0].ReplyID)
		if err != nil || m.Answer.WorkflowRun != reply.ID {
			t.Errorf("%s: the answer is of run %s, %v; want %s", how, m.Answer.WorkflowRun, err, reply.ID)
		}
	}

	post(chattest.Mention(a.Bot)+" by hand", chat.WorkflowRun{})
	answered("a person's mention", chat.WorkflowRun{}, chat.WorkflowRun{})
	post(chattest.Mention(a.Bot)+" bring it up to date", run)
	answered("a run's mention", run, run)

	later := post(chattest.Mention(a.Other)+" you too", run)
	if _, err := a.Channels.AddMember(a.Ada, a.General, a.Other); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Writing.Ask(a.Ada, later.ID, a.Other); err != nil {
		t.Fatal(err)
	}
	answered("asked again", run, run)

	if _, err := a.SetMode(a.WorkspaceAdmin(t), chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Bot}); err != nil {
		t.Fatal(err)
	}
	seen := post("The plan changed", run)
	if _, err := a.Writing.ObserveAnswer(a.As(a.Bot), seen.ID); err != nil {
		t.Fatal(err)
	}
	// Neither an observer nor a rule is granted tools, so the job names none.
	answered("observed", chat.WorkflowRun{}, run)
	if err := a.Wakes.WakeAssistant(t.Context(), wake.Request{
		ReplyID: uuid.NewV7(), AssistantID: a.Other, ChannelID: a.General, ThreadRootID: seen.ID, MessageID: seen.ID,
		Asked: chat.AskedByEventRule, Wake: wakes.Wake{Kind: wakes.WakeEventRule, ItemID: uuid.NewV7(), Instruction: "Summarize."},
	}); err != nil {
		t.Fatal(err)
	}
	answered("an event rule", chat.WorkflowRun{}, run)
}
