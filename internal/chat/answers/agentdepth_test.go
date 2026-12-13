// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package answers_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
)

// A message keeps the A2A hops its client declared, and every answer it
// opens carries them: a mention's and, later, the observer's; a wake
// carries the depth of the run that set it. More hops than a chain may
// have are refused.
func TestAnAgentsMessageHandsItsDepthToItsAnswers(t *testing.T) {
	a := chattest.NewAnswers(t)
	if _, err := a.Messages.Post(a.Ada, a.General, chat.NewMessage{Markdown: "hi", AgentDepth: chat.MaxAgentDepth + 1}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("too many hops: %v", err)
	}
	if _, err := a.Messages.Post(a.Ada, a.General, chat.NewMessage{Markdown: chattest.Mention(a.Bot) + " book it", AgentDepth: 2}); err != nil {
		t.Fatal(err)
	}
	if jobs := a.Store.Jobs(); len(jobs) != 1 || jobs[0].AgentDepth != 2 {
		t.Fatalf("the mention's job %+v", jobs)
	}
	if _, err := a.SetMode(a.WorkspaceAdmin(t), chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.Bot}); err != nil {
		t.Fatal(err)
	}
	m, err := a.Messages.Post(a.Ada, a.General, chat.NewMessage{Markdown: "who books it?", AgentDepth: 3})
	if err != nil {
		t.Fatal(err)
	}
	a.Store.Jobs()
	if _, err := a.Writing.ObserveAnswer(a.As(a.Bot), m.ID); err != nil {
		t.Fatal(err)
	}
	if jobs := a.Store.Jobs(); len(jobs) != 1 || jobs[0].AgentDepth != 3 {
		t.Fatalf("the observer's job %+v", jobs)
	}
	err = a.Wakes.WakeAssistant(t.Context(), wake.Request{
		ReplyID: uuid.NewV7(), AssistantID: a.Bot, For: a.AdaID, ChannelID: a.General, Asked: chat.AskedByMention,
		Wake: chat.Wake{Kind: chat.WakeFollowUp, ItemID: uuid.NewV7(), Instruction: "Look again.", Depth: 1, AgentDepth: 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	if jobs := a.Store.Jobs(); len(jobs) != 1 || jobs[0].AgentDepth != 3 {
		t.Fatalf("the wake's job %+v", jobs)
	}
	// An event rule that fires on an agent's message runs as deep as it.
	err = a.Wakes.WakeAssistant(t.Context(), wake.Request{
		ReplyID: uuid.NewV7(), AssistantID: a.Other, ChannelID: a.General, ThreadRootID: m.ID, MessageID: m.ID,
		Asked: chat.AskedByEventRule, Wake: chat.Wake{Kind: chat.WakeEventRule, ItemID: uuid.NewV7(), Instruction: "Summarize."},
	})
	if err != nil {
		t.Fatal(err)
	}
	if jobs := a.Store.Jobs(); len(jobs) != 1 || jobs[0].AgentDepth != 3 || jobs[0].Wake.AgentDepth != 3 {
		t.Fatalf("the event rule's job %+v", jobs)
	}
}
