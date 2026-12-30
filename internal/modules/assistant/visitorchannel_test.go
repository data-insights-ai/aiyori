// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// A hosted assistant asked in a channel it is no member of reads the
// thread alone (ReachThread), so it may not search the workspace for the
// channel's people (chat.Access.SearchesFor): it is not offered
// search_workspace (tools.ForVisitor), whose every call would fail.
func TestAnAssistantWithAThreadGrantIsOfferedNoWorkspaceSearch(t *testing.T) {
	s := newSearchingAnswers(t, runs.DefaultLimits)
	plans, err := s.chats.CreateChannel(s.ada, channels.NewChannel{Name: "plans", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	s.invocations.SetMentionWithoutMembership(true)
	if _, err := s.chats.Post(s.ada, plans.ID, chat.NewMessage{Markdown: mention(s.helper.ID) + " summarize"}); err != nil {
		t.Fatal(err)
	}
	jobs := s.chatStore.Jobs()
	if len(jobs) != 1 {
		t.Fatalf("jobs %+v", jobs)
	}
	err = s.answerer().Answer(t.Context(), jobs[0])
	if err != nil {
		t.Fatal(err)
	}
	calls := s.writer.Calls()
	if len(calls) == 0 || offersTool(calls[0], "search_workspace") {
		t.Fatalf("%d calls, the first offers search_workspace", len(calls))
	}
	// It tells the person why, rather than that no such tool exists.
	if !strings.Contains(calls[0].System, "you are no member here") {
		t.Errorf("the prompt does not say what a member could do:\n%s", calls[0].System)
	}
}

// A hosted assistant that is no member of a channel answers a mention
// there only once the workspace allows mention without membership (ADR
// 0040). Its run is paid by the channel side, as a member's mention is
// (docs/explanation/assistants.md#who-pays), and is offered only the connectors of the channel's scope
// (docs/explanation/agent-tools.md), never its asker's personal ones; the invocation is logged
// and closes with the answer.
func TestAnAssistantThatIsNoMemberAnswersInAChannelBehindTheSwitch(t *testing.T) {
	a := newAnswers(t)
	seen := &scopes{}
	a.conns = seen
	if _, err := a.bills.SetPolicy(a.admin, billing.PolicyChannelAndUser); err != nil {
		t.Fatal(err)
	}
	plans, err := a.chats.CreateChannel(a.ada, channels.NewChannel{Name: "plans", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	key, err := a.bills.CreateKey(a.ada, billing.NewKey{Scope: runs.ScopeChannel, ChannelID: plans.ID, Provider: "anthropic", Secret: "sk-plans-1234"})
	if err != nil {
		t.Fatal(err)
	}
	m, err := a.chats.Post(a.ada, plans.ID, chat.NewMessage{Markdown: mention(a.helper.ID) + " summarize"})
	if err != nil || len(m.Answers) != 0 || len(a.chatStore.Jobs()) != 0 {
		t.Fatalf("the switch off: answers %+v, %v", m.Answers, err)
	}
	a.invocations.SetMentionWithoutMembership(true)
	m, err = a.chats.Post(a.ada, plans.ID, chat.NewMessage{Markdown: mention(a.helper.ID) + " summarize"})
	if err != nil {
		t.Fatal(err)
	}
	jobs := a.chatStore.Jobs()
	if len(m.Answers) != 1 || len(jobs) != 1 {
		t.Fatalf("the switch on: answers %+v, jobs %+v", m.Answers, jobs)
	}
	if err := a.answerer().Answer(t.Context(), jobs[0]); err != nil {
		t.Fatal(err)
	}
	if got := a.reply(jobs[0]).Answer; got.State != chat.AnswerDone {
		t.Fatalf("the answer %+v", got)
	}
	run, _ := a.runs.Recorded(jobs[0].ReplyID)
	if run.Payer != runs.PayerChannel || run.KeyID != key.ID || run.Trigger != runs.TriggerMention {
		t.Errorf("run %+v", run)
	}
	if scope := seen.last(); scope.ChannelID != plans.ID || scope.PersonID != (uuid.UUID{}) {
		t.Errorf("the connectors' scope %+v", scope)
	}
	var logged []invocations.Invocation
	for _, inv := range a.invocations.Invocations() {
		if inv.ReplyID == jobs[0].ReplyID {
			logged = append(logged, inv)
		}
	}
	if len(logged) != 1 || logged[0].Member || logged[0].Outcome != invocations.OutcomeAnswered || logged[0].Grant.Reach != invocations.ReachThread {
		t.Errorf("logged %+v", logged)
	}
}
