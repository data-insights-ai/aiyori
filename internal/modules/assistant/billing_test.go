// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

func TestTheKeyThatPaysIsRecordedAndCharged(t *testing.T) {
	a := newAnswers(t)
	if _, err := a.bills.SetPolicy(a.admin, billing.PolicyMixed); err != nil {
		t.Fatal(err)
	}
	// ada owns #general, so she gives it its key.
	key, err := a.bills.CreateKey(a.ada, billing.NewKey{
		Scope: runs.ScopeChannel, ChannelID: a.general, Provider: "anthropic", Secret: "sk-channel-1234", MonthlyLimit: new(billing.Micros(500)),
	})
	if err != nil {
		t.Fatal(err)
	}
	j := a.ask(mention(a.helper.ID)+" hi", uuid.UUID{})
	if err := a.answerer().Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	if calls := a.writer.Calls(); len(calls) != 1 || calls[0].Secret != "sk-channel-1234" || calls[0].Provider != "anthropic" {
		t.Fatalf("calls %+v", calls)
	}
	run, _ := a.runs.Recorded(j.ReplyID)
	if run.KeyID != key.ID || run.KeyScope != runs.ScopeChannel || run.Provider != "anthropic" || run.State != chat.AnswerDone {
		t.Errorf("run %+v", run)
	}
	entry := a.audit.Entries()[len(a.audit.Entries())-1]
	if entry.Action != audit.AssistantAnswered || entry.Details["key"] != key.ID.String() || entry.Details["keyScope"] != "channel" {
		t.Errorf("audit %+v", entry)
	}
	if containsSecret(entry.Details) {
		t.Errorf("the audit entry holds the key: %+v", entry.Details)
	}
	// The answer cost 400 of the 500; the next call still runs, and after
	// it the channel's budget is used up.
	for _, want := range []chat.AnswerProblem{"", chat.ProblemChannelLimit} {
		j := a.ask(mention(a.helper.ID)+" again", uuid.UUID{})
		if err := a.answerer().Answer(t.Context(), j); err != nil {
			t.Fatal(err)
		}
		if got := a.reply(j).Answer; got.Problem != want {
			t.Errorf("answer %+v, want %q", got, want)
		}
	}
	if calls := a.writer.Calls(); len(calls) != 2 {
		t.Errorf("%d calls: a refused answer called the model", len(calls))
	}
}

func containsSecret(details map[string]string) bool {
	for _, v := range details {
		if v == "sk-channel-1234" || v == "1234" {
			return true
		}
	}
	return false
}

func TestAKeyOfAnotherProviderIsAMisconfiguration(t *testing.T) {
	a := newAnswers(t)
	bills, _ := assistanttest.NewBilling(a.runs, a.harness, nil, nil)
	a.billing = bills
	if _, err := bills.CreateKey(a.admin, billing.NewKey{Scope: runs.ScopeOrganization, Provider: "openai", Secret: "sk-openai-12345"}); err != nil {
		t.Fatal(err)
	}
	j := a.ask(mention(a.helper.ID)+" hi", uuid.UUID{})
	if err := a.answerer().Answer(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	if got := a.reply(j).Answer; got.Problem != chat.ProblemWrongProvider || len(a.writer.Calls()) != 0 {
		t.Errorf("answer %+v after %d calls", got, len(a.writer.Calls()))
	}
}

// A direct conversation of several people holds no channel key: under
// channel_and_user a mention in it is paid on the personal side.
func TestAMentionInAGroupConversationIsPaidByThePerson(t *testing.T) {
	a := newAnswers(t)
	if _, err := a.bills.SetPolicy(a.admin, billing.PolicyChannelAndUser); err != nil {
		t.Fatal(err)
	}
	key, err := a.bills.CreateKey(a.ada, billing.NewKey{Scope: runs.ScopePerson, Provider: "anthropic", Secret: "sk-ada-own-5678"})
	if err != nil {
		t.Fatal(err)
	}
	run, _ := a.answerInGroup()
	if run.KeyID != key.ID || run.Payer != runs.PayerPersonal || run.Trigger != runs.TriggerMention || run.State != chat.AnswerDone {
		t.Errorf("run %+v", run)
	}
}

// A refused call records the side billing chose, not the trigger's: here
// the personal one, whose key is missing.
func TestARefusedCallRecordsTheSideThatWouldHavePaid(t *testing.T) {
	a := newAnswers(t)
	if _, err := a.bills.SetPolicy(a.admin, billing.PolicyChannelAndUser); err != nil {
		t.Fatal(err)
	}
	run, entry := a.answerInGroup()
	if run.Problem != chat.ProblemNoPersonalKey || run.Payer != runs.PayerPersonal || run.KeyScope != "" {
		t.Errorf("run %+v", run)
	}
	if entry.Action != audit.AssistantAnswered || entry.Details["payer"] != "personal" || entry.Details["problem"] != "noPersonalKey" {
		t.Errorf("audit %+v", entry.Details)
	}
	if calls := a.writer.Calls(); len(calls) != 0 {
		t.Errorf("a refused answer called the model: %+v", calls)
	}
}

// answerInGroup has ada mention the helper in a direct conversation with
// bob and answers it; it returns the run and its audit entry.
func (a *rig) answerInGroup() (runs.Run, audit.Entry) {
	a.t.Helper()
	_, bob := a.member()
	group, err := a.chats.OpenDirect(a.ada, []uuid.UUID{bob, a.helper.ID})
	if err != nil {
		a.t.Fatal(err)
	}
	if _, err := a.chats.Post(a.ada, group.ID, chat.NewMessage{Markdown: mention(a.helper.ID) + " hi"}); err != nil {
		a.t.Fatal(err)
	}
	jobs := a.chatStore.Jobs()
	if len(jobs) != 1 {
		a.t.Fatalf("%d jobs", len(jobs))
	}
	if err := a.answerer().Answer(a.t.Context(), jobs[0]); err != nil {
		a.t.Fatal(err)
	}
	run, _ := a.runs.Recorded(jobs[0].ReplyID)
	entries := a.audit.Entries()
	return run, entries[len(entries)-1]
}
