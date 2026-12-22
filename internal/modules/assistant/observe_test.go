// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant_test

import (
	"context"
	"iter"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/answering"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// decider is the small model: it answers every call of the cheapest
// model with decision and hands the others to the assistant's own model.
type decider struct {
	mu       sync.Mutex
	decision string
	main     runs.Writer
	decided  []runs.Call
	answered []runs.Call
	// stall makes a decision wait for its end, then fail without usage.
	stall bool
}

// Estimate implements assistant.Writer as the assistant's own model does.
func (d *decider) Estimate(c runs.Call, text string) runs.Usage {
	return d.main.Estimate(c, text)
}

// ToolSearch implements assistant.Writer as the assistant's own model does.
func (d *decider) ToolSearch(provider, model string) bool { return d.main.ToolSearch(provider, model) }

func (d *decider) Stream(ctx context.Context, c runs.Call) iter.Seq2[runs.Delta, error] {
	d.mu.Lock()
	defer d.mu.Unlock()
	if c.Model != "claude-haiku-5" {
		d.answered = append(d.answered, c)
		return d.main.Stream(ctx, c)
	}
	d.decided = append(d.decided, c)
	if d.stall {
		return func(yield func(runs.Delta, error) bool) {
			<-ctx.Done()
			yield(runs.Delta{}, ctx.Err())
		}
	}
	return func(yield func(runs.Delta, error) bool) {
		if yield(runs.Delta{Text: d.decision}, nil) {
			yield(runs.Delta{Usage: &runs.Usage{Model: c.Model, InputTokens: 80, OutputTokens: 6, CostUSD: 0.00002}}, nil)
		}
	}
}

// observed is #general observed by Helper, with the small model's
// decision set by each test.
type observed struct {
	*rig
	decider *decider
}

func newObserved(t *testing.T, decision string) *observed {
	t.Helper()
	a := newAnswers(t)
	admin := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin, SessionID: uuid.NewV7()})
	set := chat.AssistantSetting{Mode: chat.AssistantObserve, ObserverID: a.helper.ID}
	if _, err := a.chats.UpdateChannel(admin, a.general, channels.ChannelChange{Assistant: &set}); err != nil {
		t.Fatal(err)
	}
	return &observed{rig: a, decider: &decider{decision: decision, main: a.writer}}
}

func (o *observed) observer() *answering.Answerer { return o.observerOn(o.runs) }

// observerOn is the observer whose runs store records.
func (o *observed) observerOn(store runs.Runs) *answering.Answerer {
	return answering.NewAnswerer(answering.AnswererPorts{
		Turn: answering.TurnPorts{
			Store: o.store, Runs: store, Accounts: o.identities, Models: o.models, Writer: o.decider, Chat: o.chats, People: o.identities, Audit: o.audit,
		},
		Tools: answering.ToolPorts{Skills: o.skills, SkillProposals: o.proposals},
		Spend: answering.SpendPorts{Billing: o.billing},
		Now:   func() time.Time { return o.now },
	}, o.limits)
}

// say posts text as ada and returns the observer's job.
func (o *observed) say(text string) chat.ObserveJob {
	o.t.Helper()
	if _, err := o.chats.Post(o.ada, o.general, chat.NewMessage{Markdown: text}); err != nil {
		o.t.Fatal(err)
	}
	jobs := o.chatStore.Observed()
	if len(jobs) != 1 {
		o.t.Fatalf("%d observe jobs", len(jobs))
	}
	return jobs[0]
}

func (o *observed) observe(j chat.ObserveJob) {
	o.t.Helper()
	if err := o.observer().Observe(o.t.Context(), j); err != nil {
		o.t.Fatal(err)
	}
}

// The small model's "no" costs no call of the assistant's own model: the
// decision is the one call, paid on the channel side, recorded as the
// assistant's own run and audited by ids.
func TestTheSmallModelsNoCostsNoCallOfTheMainModel(t *testing.T) {
	o := newObserved(t, `{"act":"none"}`)
	o.governed()
	j := o.say("The build is green again.")
	o.observe(j)
	if len(o.decider.decided) != 1 || len(o.decider.answered) != 0 || len(o.chatStore.Jobs()) != 0 {
		t.Fatalf("decided %d, answered %d", len(o.decider.decided), len(o.decider.answered))
	}
	call := o.decider.decided[0]
	layered(t, call.System)
	if call.MaxTokens > 100 || !strings.Contains(promptOf(call), `"id":"`+j.MessageID.String()+`"`) || strings.Contains(call.System, "The build is green") {
		t.Errorf("call %+v", call)
	}
	run, ok := o.runs.Recorded(j.DecisionID)
	if !ok || run.Trigger != runs.TriggerObserve || run.Payer != runs.PayerChannel || run.RequestedBy != o.helper.ID ||
		run.State != chat.AnswerDone || run.Usage.Model != "claude-haiku-5" || run.MessageID != j.MessageID {
		t.Errorf("run %+v", run)
	}
	entries := o.audit.Entries()
	last := entries[len(entries)-1]
	if last.Action != audit.AssistantObserved || last.Actor != o.helper.ID || last.Details["act"] != "none" || last.Target != "messages/"+j.MessageID.String() {
		t.Errorf("audit %+v", last)
	}
}

// The small model's "reply" opens an answer in the message's thread, which
// the assistant's own model writes, paid by the channel side and counted
// against no person.
func TestTheSmallModelsReplyHasTheMainModelAnswer(t *testing.T) {
	o := newObserved(t, "Sure: ```json\n{\"act\":\"reply\"}\n```")
	o.governed()
	j := o.say("Does anyone know when the release is?")
	o.observe(j)
	jobs := o.chatStore.Jobs()
	if len(jobs) != 1 || jobs[0].Asked != chat.AskedByObserver || jobs[0].MessageID != j.MessageID {
		t.Fatalf("answer jobs %+v", jobs)
	}
	if err := o.observer().Answer(t.Context(), jobs[0]); err != nil {
		t.Fatal(err)
	}
	if len(o.decider.answered) != 1 || o.decider.answered[0].Model != "claude-sonnet-5-5" ||
		!strings.Contains(o.decider.answered[0].System, "You read this channel") {
		t.Fatalf("answered %+v", o.decider.answered)
	}
	layered(t, o.decider.answered[0].System)
	reply := o.reply(jobs[0])
	if reply.Markdown != "Hello there." || reply.ThreadRootID != j.MessageID || reply.Answer.For != o.adaID {
		t.Errorf("reply %+v", reply)
	}
	run, _ := o.runs.Recorded(jobs[0].ReplyID)
	if run.Trigger != runs.TriggerObserveReply || run.RequestedBy != o.helper.ID || run.Payer != runs.PayerChannel {
		t.Errorf("run %+v", run)
	}
	// A job that runs again opens no second answer.
	o.observe(j)
	if jobs := o.chatStore.Jobs(); len(jobs) != 0 {
		t.Errorf("again: %+v", jobs)
	}
}

// A reaction is the observer's own, on the message.
func TestTheSmallModelsReactionIsTheObserversOwn(t *testing.T) {
	o := newObserved(t, `{"act":"react","emoji":"👍"}`)
	j := o.say("Deployed.")
	o.observe(j)
	page, err := o.chats.Messages(o.ada, o.general, uuid.UUID{}, 5)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range page.Items {
		if m.ID == j.MessageID && (len(m.Reactions) != 1 || m.Reactions[0].Emoji != "👍" || m.Reactions[0].UserIDs[0] != o.helper.ID) {
			t.Errorf("reactions %+v", m.Reactions)
		}
	}
	if len(o.decider.answered) != 0 {
		t.Error("the main model was called")
	}
}

// An answer that is no decision, or an act the code does not know, is
// nothing.
func TestAnythingButADecisionIsNothing(t *testing.T) {
	for _, text := range []string{"I would reply.", `{"act":"post","channel":"#all"}`, `{"act":"react"}`} {
		o := newObserved(t, text)
		o.observe(o.say("Lunch?"))
		if len(o.chatStore.Jobs()) != 0 || len(o.decider.answered) != 0 {
			t.Errorf("%q acted", text)
		}
	}
}

// A disabled observer reads nothing.
func TestADisabledObserverReadsNothing(t *testing.T) {
	o := newObserved(t, `{"act":"none"}`)
	j := o.say("three")
	if _, err := o.identities.SetAssistantDisabled(o.admin, o.helper.ID, true); err != nil {
		t.Fatal(err)
	}
	o.observe(j)
	if len(o.decider.decided) != 0 {
		t.Errorf("disabled: %d decisions", len(o.decider.decided))
	}
}

// pausedUntil is when #general's observer reads again, as members see it.
func (o *observed) pausedUntil() time.Time {
	o.t.Helper()
	c, err := o.chats.Channel(o.ada, o.general)
	if err != nil {
		o.t.Fatal(err)
	}
	return c.ObservePause.Until
}

// At its decisions of the hour a channel pauses observing until the
// oldest of them is an hour old, and tells its readers.
func TestTheDecisionsCapPausesObserving(t *testing.T) {
	o := newObserved(t, `{"act":"none"}`)
	o.limits.ObserveDecisionsPerHour = 1
	first := o.now
	o.observe(o.say("one"))
	o.now = o.now.Add(10 * time.Minute)
	o.chatStore.Events()
	o.observe(o.say("two"))
	if len(o.decider.decided) != 1 {
		t.Errorf("over the cap: %d decisions", len(o.decider.decided))
	}
	if got := o.pausedUntil(); !got.Equal(first.Add(time.Hour)) {
		t.Errorf("paused until %v, want %v", got, first.Add(time.Hour))
	}
	if o.count(chat.ChannelUpdated) != 1 {
		t.Error("no channel.updated for the pause")
	}
	// Once the first decision is an hour old, the observer decides again.
	o.now = first.Add(time.Hour)
	o.observe(o.say("three"))
	if len(o.decider.decided) != 2 {
		t.Errorf("after the pause: %d decisions", len(o.decider.decided))
	}
}

// At its answers of the hour the small model still decides, and reacts,
// but no answer opens: the channel pauses until the oldest answer is an
// hour old.
func TestTheAnswersCapPausesObservingWithoutAnAnswer(t *testing.T) {
	o := newObserved(t, `{"act":"reply"}`)
	o.limits.ObserveAnswersPerHour = 1
	o.observe(o.say("Who has the keys?"))
	jobs := o.chatStore.Jobs()
	if len(jobs) != 1 {
		t.Fatalf("%d answers", len(jobs))
	}
	if err := o.observer().Answer(t.Context(), jobs[0]); err != nil {
		t.Fatal(err)
	}
	o.observe(o.say("And the code?"))
	if len(o.decider.decided) != 2 || len(o.chatStore.Jobs()) != 0 || len(o.decider.answered) != 1 {
		t.Errorf("decided %d, answered %d", len(o.decider.decided), len(o.decider.answered))
	}
	if got := o.pausedUntil(); !got.Equal(o.now.Add(time.Hour)) {
		t.Errorf("paused until %v", got)
	}
}

// observerPaused are the requests to tell admins of a pause.
func (o *observed) observerPaused() []notify.Request {
	var out []notify.Request
	for _, m := range o.chatStore.Notices() {
		if r, ok := m.(notify.Request); ok && len(r.Recipients) == 1 && r.Recipients[0].Source == notify.Source("observerPaused") {
			out = append(out, r)
		}
	}
	return out
}

// Billing refusing the observer at a monthly limit pauses it until the
// next month in UTC, visibly, and tells the workspace's admins once; the
// observer holds the per-person default like anyone.
func TestASpendingLimitPausesTheObserverUntilNextMonth(t *testing.T) {
	o := newObserved(t, `{"act":"none"}`)
	// Billing refuses a minute after the mode was set, on chat's real clock.
	o.now = time.Now().Add(time.Minute)
	if _, err := o.bills.SetPersonLimit(o.admin, o.helper.ID, 0); err != nil {
		t.Fatal(err)
	}
	o.chatStore.Notices()
	j := o.say("one")
	o.observe(j)
	o.observe(j)
	c, err := o.chats.Channel(o.ada, o.general)
	if err != nil {
		t.Fatal(err)
	}
	at := o.now.UTC()
	want := time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0)
	if !c.ObservePause.Until.Equal(want) || c.ObservePause.Reason != chat.PauseSpendingLimit || len(o.decider.decided) != 0 {
		t.Errorf("pause %+v, %d decisions", c.ObservePause, len(o.decider.decided))
	}
	told := o.observerPaused()
	adminID, _ := identity.PrincipalFrom(o.admin)
	if len(told) != 2 || told[0].ID != told[1].ID || told[0].Recipients[0].UserID != adminID.UserID || told[0].ChannelID != o.general {
		t.Errorf("told %+v", told)
	}
}

// Any other refusal of billing (here: no channel key) pauses for an hour.
func TestAnotherBillingRefusalPausesTheObserverForAnHour(t *testing.T) {
	o := newObserved(t, `{"act":"none"}`)
	o.now = time.Now().Add(time.Minute)
	if _, err := o.bills.SetPolicy(o.admin, billing.PolicyChannelAndUser); err != nil {
		t.Fatal(err)
	}
	o.observe(o.say("one"))
	c, err := o.chats.Channel(o.ada, o.general)
	if err != nil {
		t.Fatal(err)
	}
	if !c.ObservePause.Until.Equal(o.now.Add(time.Hour)) || c.ObservePause.Reason != chat.PauseBilling || len(o.observerPaused()) != 1 {
		t.Errorf("pause %+v, told %+v", c.ObservePause, o.observerPaused())
	}
}
