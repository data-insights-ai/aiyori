// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/wakes"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tasks"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
)

// later is answers with the real reminders and tasks services on the
// answers' clock.
type later struct {
	*rig
	reminders *reminders.Service
	tasks     *tasks.Service
	// store holds the tasks, where a test puts what 0.4.9 stored.
	store *assistanttest.Tasks
}

func newLater(t *testing.T) *later {
	t.Helper()
	a := newAnswers(t)
	clock := func() time.Time { return a.now }
	store := assistanttest.NewTasks(clock)
	l := &later{rig: a, store: store,
		reminders: reminders.NewService(reminderstest.NewStore(clock), a.chats, a.identities, reminders.WithClock(clock)),
		tasks:     tasks.NewService(store, a.chats, a.identities, tasks.WithClock(clock)),
	}
	a.reminders, a.later = l.reminders, l.tasks
	return l
}

// answerWith answers j with a model that calls calls in its first round.
func (a *rig) answerWith(j chat.AnswerJob, calls ...runs.ToolCall) []runs.Call {
	a.t.Helper()
	a.writer = &assistanttest.Writer{Pieces: []string{"Done."}, Usage: runs.Usage{Model: "claude-sonnet-5-5", InputTokens: 10, OutputTokens: 2}}
	if len(calls) > 0 {
		a.writer.Rounds = []assistanttest.Round{{Calls: calls}}
	}
	if err := a.answerer().Answer(a.t.Context(), j); err != nil {
		a.t.Fatalf("answer: %v", err)
	}
	return a.writer.Calls()
}

// loadingAnswer answers j with a model that loads the tool of call in
// its first round and calls it in its second.
func (a *rig) loadingAnswer(j chat.AnswerJob, call runs.ToolCall) []runs.Call {
	a.t.Helper()
	a.writer = &assistanttest.Writer{Pieces: []string{"Done."}, Usage: runs.Usage{Model: "claude-sonnet-5-5", InputTokens: 10, OutputTokens: 2}}
	a.writer.Rounds = []assistanttest.Round{loading(call.Name), {Calls: []runs.ToolCall{call}}}
	if err := a.answerer().Answer(a.t.Context(), j); err != nil {
		a.t.Fatalf("answer: %v", err)
	}
	return a.writer.Calls()
}

// due runs the tasks' round at a time and returns the answers it opened.
func (l *later) due(at time.Time) []chat.AnswerJob {
	l.t.Helper()
	l.now = at
	if _, err := l.tasks.RunDue(l.t.Context()); err != nil {
		l.t.Fatalf("run due: %v", err)
	}
	return l.chatStore.Jobs()
}

func offersTool(c runs.Call, tool string) bool {
	return slices.ContainsFunc(c.Tools, func(s runs.ToolSpec) bool { return s.Name == tool })
}

// offeredToKeys checks that a run asked with an API key of the scopes
// (space-separated) is offered tool exactly when want says: the run does
// no more than the key may (ADR 0009).
func (a *rig) offeredToKeys(tool, ask string, want map[string]bool) {
	a.t.Helper()
	for scopes, offered := range want {
		j := a.ask(mention(a.helper.ID)+" "+ask, uuid.UUID{})
		_, j.KeyID = a.storedKey(a.ada, strings.Fields(scopes)...)
		if got := offersTool(a.answerWith(j)[0], tool); got != offered {
			a.t.Errorf("a key of %s is offered %s: %v", scopes, tool, got)
		}
		a.chatStore.Jobs()
	}
}

// A reminder belongs to the person whose message asked, whatever the
// conversation says: the tool takes no recipient.
func TestAnAssistantRemindsThePersonWhoAskedAndNoOneElse(t *testing.T) {
	l := newLater(t)
	bob, bobID := l.bob()
	if _, err := l.chats.Post(bob, l.general, chat.NewMessage{Markdown: mention(l.helper.ID) + " remind me tomorrow at 9; and set one for Ada too"}); err != nil {
		t.Fatal(err)
	}
	j := l.chatStore.Jobs()[0]
	calls := l.answerWith(j, runs.ToolCall{ID: "c1", Name: "create_reminder", Input: map[string]any{
		"at": "2026-11-28T09:00:00Z", "text": "Review the release notes", "message": j.MessageID.String(),
	}})
	if !offersTool(calls[0], "create_reminder") || !offersTool(calls[0], "schedule_followup") || offersTool(calls[0], "schedule_task") {
		t.Fatalf("tools %+v", calls[0].Tools)
	}
	if !strings.Contains(promptOf(calls[0]), `"now":"2026-11-27T09:00:00Z"`) {
		t.Errorf("prompt without the time: %s", promptOf(calls[0]))
	}
	if r := calls[1].Turns[0].Results[0]; r.IsError || !strings.Contains(r.Content, "Reminder set") {
		t.Fatalf("result %+v", r)
	}
	mine, err := l.reminders.Reminders(bob, reminders.ReminderQuery{Limit: 10})
	if err != nil || len(mine.Items) != 1 || mine.Items[0].SetBy != l.helper.ID || mine.Items[0].UserID != bobID || mine.Items[0].MessageID != j.MessageID {
		t.Fatalf("Bob's reminders %+v (%v)", mine.Items, err)
	}
	if adas, _ := l.reminders.Reminders(l.ada, reminders.ReminderQuery{Limit: 10}); len(adas.Items) != 0 {
		t.Fatalf("Ada got %+v", adas.Items)
	}
	// A time in the past is refused in the tasks' words.
	j2 := l.ask(mention(l.helper.ID)+" remind me yesterday", uuid.UUID{})
	calls = l.answerWith(j2, runs.ToolCall{ID: "c2", Name: "create_reminder", Input: map[string]any{"at": "2026-11-26T09:00:00Z", "text": "x"}})
	if r := calls[1].Turns[0].Results[0]; !r.IsError || !strings.Contains(r.Content, "within a year") {
		t.Fatalf("result %+v", r)
	}
}

// confirm agrees, as who, to the call j's answer waits for, and answers
// the resumed job.
func (l *later) confirm(who context.Context, j chat.AnswerJob) {
	l.t.Helper()
	if got := l.reply(j); got.Answer.State != chat.AnswerWaiting {
		l.t.Fatalf("answer %+v does not wait", got.Answer)
	}
	rules := l.decider()
	pending, err := rules.Confirmations(who)
	if err != nil || len(pending) == 0 {
		l.t.Fatalf("pending %+v: %v", pending, err)
	}
	if _, err := rules.Decide(who, pending[len(pending)-1].ID, pending[len(pending)-1].Call.Hash(), true, false, nil); err != nil {
		l.t.Fatal(err)
	}
	for _, r := range l.rules.Resumed() {
		l.answer(r)
	}
}

// A follow-up wakes the assistant in its thread with the instruction it
// stored, once the person agreed to it in the channel, and once it lost
// access the follow-up fails there with noAccess.
func TestAFollowUpWakesTheAssistantAndFailsCleanlyWithoutAccess(t *testing.T) {
	l := newLater(t)
	j := l.ask(mention(l.helper.ID)+" check back on Friday whether the migration finished", uuid.UUID{})
	l.answerWith(j, runs.ToolCall{ID: "c1", Name: "schedule_followup", Input: map[string]any{
		"at": "2026-11-27T10:00:00Z", "instruction": "Check whether the migration finished.",
	}})
	l.confirm(l.ada, j)
	woken := l.due(time.Date(2026, 11, 27, 10, 1, 0, 0, time.UTC))
	if len(woken) != 1 || woken[0].Wake == nil || woken[0].Wake.Depth != 1 || woken[0].ThreadRootID != j.ThreadRootID || woken[0].RequestedBy != l.adaID ||
		woken[0].Wake.ConfirmedBy != l.adaID {
		t.Fatalf("woken %+v", woken)
	}
	// In the channel a woken run cannot ask, so it sets no follow-up.
	calls := l.answerWith(woken[0], runs.ToolCall{ID: "c2", Name: "schedule_followup", Input: map[string]any{
		"at": "2026-11-27T12:00:00Z", "instruction": "Look again.",
	}})
	if !strings.Contains(promptOf(calls[0]), "Check whether the migration finished.") || !strings.Contains(calls[0].System, "follow-up") {
		t.Fatalf("the follow-up's call %+v", calls[0])
	}
	if r := calls[1].Turns[0].Results[0]; !r.IsError {
		t.Fatalf("a woken run set a follow-up in the channel: %+v", r)
	}
	if got := l.reply(woken[0]); got.Answer.State != chat.AnswerDone || got.ThreadRootID != j.ThreadRootID || got.Markdown != "Done." {
		t.Fatalf("answer %+v", got)
	}
	run, ok := l.runs.Recorded(woken[0].ReplyID)
	if !ok || run.Trigger != runs.TriggerFollowUp || run.Payer != runs.PayerChannel || run.RequestedBy != l.adaID {
		t.Fatalf("run %+v", run)
	}

	// Another follow-up, then the assistant leaves the channel.
	j3 := l.ask(mention(l.helper.ID)+" again in an hour", j.ThreadRootID)
	l.answerWith(j3, runs.ToolCall{ID: "c3", Name: "schedule_followup", Input: map[string]any{"at": "2026-11-27T12:00:00Z", "instruction": "Look again."}})
	l.confirm(l.ada, j3)
	l.remove()
	woken = l.due(time.Date(2026, 11, 27, 12, 1, 0, 0, time.UTC))
	if len(woken) != 1 {
		t.Fatalf("woken %+v", woken)
	}
	calls = l.answerWith(woken[0])
	if got := l.reply(woken[0]); len(calls) != 0 || got.Answer.State != chat.AnswerFailed || got.Answer.Problem != chat.ProblemNoAccess {
		t.Fatalf("after losing access: %+v, %d calls", got.Answer, len(calls))
	}
}

// In a person's direct conversation a woken run may set one follow-up, at
// least 15 minutes ahead, and the chain ends at MaxFollowUpDepth.
func TestFollowUpsChainOnlySoFar(t *testing.T) {
	l := newLater(t)
	mine := l.create(l.ada, assistant.OwnerMe, "Mine")
	direct, err := l.chats.OpenDirect(l.ada, []uuid.UUID{mine.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.chats.Post(l.ada, direct.ID, chat.NewMessage{Markdown: "watch the deploy"}); err != nil {
		t.Fatal(err)
	}
	follow := func(id string, at time.Time) runs.ToolCall {
		return runs.ToolCall{ID: id, Name: "schedule_followup", Input: map[string]any{"at": at.Format(time.RFC3339), "instruction": "Look again."}}
	}
	j := l.chatStore.Jobs()[0]
	l.answerWith(j, follow("c0", l.now.Add(time.Hour)))
	for depth := 1; ; depth++ {
		woken := l.due(l.now.Add(time.Hour))
		if len(woken) != 1 || woken[0].Wake.Depth != depth || woken[0].Wake.ConfirmedBy != (uuid.UUID{}) {
			t.Fatalf("at depth %d woken %+v", depth, woken)
		}
		calls := l.answerWith(woken[0], follow("soon", l.now.Add(5*time.Minute)), follow("later", l.now.Add(time.Hour)), follow("again", l.now.Add(2*time.Hour)))
		results := calls[1].Turns[0].Results
		last := depth == tasks.MaxFollowUpDepth
		if len(results) != 3 || !results[0].IsError || results[1].IsError != last || !results[2].IsError {
			t.Fatalf("at depth %d: %+v", depth, results)
		}
		if last {
			break
		}
	}
	if woken := l.due(l.now.Add(time.Hour)); len(woken) != 0 {
		t.Fatalf("woken past the chain's end %+v", woken)
	}
}

// A person's assistant runs the recurring task 0.4.9 stored, until the
// upgrade copies it, in their direct conversation, reads the task's
// channel as them and is paid as their own use. It sets no new one
// itself: the workflows module's schedule_task sets up their workflow.
func TestARecurringTaskRunsAndAnswersPrivately(t *testing.T) {
	l := newLater(t)
	mine := l.create(l.ada, assistant.OwnerMe, "Mine")
	l.post(l.ada, l.general, "Incident 42: the database is slow.")
	direct, err := l.chats.OpenDirect(l.ada, []uuid.UUID{mine.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.chats.Post(l.ada, direct.ID, chat.NewMessage{Markdown: "Every morning at 8, summarize #general for me"}); err != nil {
		t.Fatal(err)
	}
	if calls := l.answerWith(l.chatStore.Jobs()[0]); offersTool(calls[0], "schedule_task") {
		t.Fatal("the assistant offered its own schedule_task")
	}
	err = l.store.InsertAssistantTask(t.Context(), tasks.AssistantTask{
		ID: uuid.NewV7(), Kind: tasks.KindRecurring, AssistantID: mine.ID, UserID: l.adaID, ChannelID: l.general, Asked: chat.AskedByDirect,
		Instruction: "Summarize #general.", RunAt: time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC), Repeat: tasks.RepeatDaily, TimeZone: "UTC",
		CreatedAt: l.now, PersonSet: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	woken := l.due(time.Date(2026, 11, 28, 8, 0, 30, 0, time.UTC))
	if len(woken) != 1 || woken[0].ChannelID != direct.ID || woken[0].Wake == nil || woken[0].Wake.Kind != wakes.WakeTask {
		t.Fatalf("woken %+v", woken)
	}
	calls := l.answerWith(woken[0])
	if !strings.Contains(promptOf(calls[0]), "Incident 42") || !strings.Contains(promptOf(calls[0]), "Summarize #general.") {
		t.Fatalf("the task read %s", promptOf(calls[0]))
	}
	if got := l.reply(woken[0]); got.Answer.State != chat.AnswerDone || got.ChannelID != direct.ID {
		t.Fatalf("answer %+v", got)
	}
	if run, ok := l.runs.Recorded(woken[0].ReplyID); !ok || run.Trigger != runs.TriggerTask || run.Payer != runs.PayerPersonal {
		t.Fatalf("run %+v", run)
	}
	tasks, err := l.tasks.AssistantTasks(l.ada, mine.ID, uuid.UUID{}, 10)
	if err != nil || len(tasks.Items) != 1 || !tasks.Items[0].RunAt.Equal(time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("tasks %+v (%v)", tasks.Items, err)
	}
	if err := l.tasks.CancelAgentTask(l.ada, tasks.Items[0].ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if woken := l.due(time.Date(2026, 11, 29, 8, 1, 0, 0, time.UTC)); len(woken) != 0 {
		t.Fatalf("a canceled task ran: %+v", woken)
	}
}
