// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wake"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// scopes records the run scopes a run lists its connectors' tools with;
// it offers none.
type scopes struct {
	mu   sync.Mutex
	seen []runs.RunScope
}

func (s *scopes) Tools(_ context.Context, sc runs.RunScope) (connectors.Offer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = append(s.seen, sc)
	return connectors.Offer{}, nil
}

func (s *scopes) last() runs.RunScope {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen[len(s.seen)-1]
}

func (*scopes) Call(context.Context, runs.RunScope, connectors.Tool, map[string]any, bool) (connectors.Result, error) {
	return connectors.Result{}, nil
}

func (*scopes) TaskStatus(context.Context, runs.RunScope, uuid.UUID, string) (connectors.Task, error) {
	return connectors.Task{}, nil
}

func (*scopes) TaskResult(context.Context, runs.RunScope, uuid.UUID, string) (connectors.Result, error) {
	return connectors.Result{}, nil
}

func (*scopes) CancelTask(context.Context, runs.RunScope, uuid.UUID, string) error { return nil }

// A run an outside agent asked deep in a chain (the hops its message
// declared, one short of the deepest: a message at the deepest asks no
// agent, ADR 0040) sets a follow-up; the run it wakes, and the follow-up
// that run sets, stay as deep, so the chain of agents cannot go on
// through the schedule.
func TestADeepChainDoesNotGoOnThroughAFollowUp(t *testing.T) {
	l := newLater(t)
	seen := &scopes{}
	l.conns = seen
	mine := l.create(l.ada, assistant.OwnerMe, "Mine")
	deep := runs.MaxAgentDepth - 1
	direct, err := l.chats.OpenDirect(l.ada, []uuid.UUID{mine.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.chats.Post(l.ada, direct.ID, chat.NewMessage{Markdown: "ask the travel agent again tomorrow", AgentDepth: deep}); err != nil {
		t.Fatal(err)
	}
	follow := func(id string) runs.ToolCall {
		return runs.ToolCall{ID: id, Name: "schedule_followup", Input: map[string]any{
			"at": l.now.Add(time.Hour).Format(time.RFC3339), "instruction": "Ask again.",
		}}
	}
	l.answerWith(l.chatStore.Jobs()[0], follow("c0"))
	if got := seen.last().AgentDepth; got != deep {
		t.Fatalf("the asked run's depth %d", got)
	}
	for range 2 {
		woken := l.due(l.now.Add(time.Hour))
		if len(woken) != 1 || woken[0].Wake.AgentDepth != deep {
			t.Fatalf("woken %+v", woken)
		}
		l.answerWith(woken[0], follow("again"))
		if got := seen.last().AgentDepth; got != deep {
			t.Fatalf("the woken run's depth %d", got)
		}
	}
}

// A woken run at the deepest that waits for its script resumes as the
// woken run it is, at the deepest: the confirmation keeps its wake and
// depth, as the postgres store does (its integration test), though the
// run has no message that asked.
func TestAWokenRunResumesAsItselfAtItsDepth(t *testing.T) {
	s := newScripts(t, 2000)
	seen := &scopes{}
	s.conns = seen
	err := s.chats.WakeAssistant(t.Context(), wake.Request{
		ReplyID: uuid.NewV7(), AssistantID: s.helper.ID, For: s.adaID, ChannelID: s.general, Asked: chat.AskedByMention,
		Wake: wakes.Wake{Kind: wakes.WakeFollowUp, ItemID: uuid.NewV7(), Instruction: "Convert rows.csv.", Depth: 1, AgentDepth: runs.MaxAgentDepth},
	})
	if err != nil {
		t.Fatal(err)
	}
	j := s.chatStore.Jobs()[0]
	s.writer.Rounds = []assistanttest.Round{{Calls: []runs.ToolCall{runScript("call-1", "rows.csv")}}, {Pieces: []string{"Done."}}}
	s.answer(j)
	s.run()
	resumed := s.rules.Resumed()
	if len(resumed) != 1 || resumed[0].Wake == nil || resumed[0].Wake.Instruction != "Convert rows.csv." || resumed[0].AgentDepth != runs.MaxAgentDepth {
		t.Fatalf("resumed %+v", resumed)
	}
	s.answer(resumed[0])
	if got := s.reply(j); got.Answer.State != chat.AnswerDone || got.Markdown != "Done." {
		t.Fatalf("the resumed answer %+v", got.Answer)
	}
	if got := seen.last().AgentDepth; len(seen.seen) < 2 || got != runs.MaxAgentDepth {
		t.Errorf("the resumed run's depth %d after %d runs", got, len(seen.seen))
	}
}
