// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// own stores an enabled workflow of the owner's own (scope person).
func (w *world) own(def string) workflows.Workflow {
	w.t.Helper()
	wf, err := w.defs.Create(w.as(w.owner), workflows.Request{Scope: workflows.ScopePerson, Name: "Mine", Definition: []byte(def)})
	if err != nil {
		w.t.Fatal(err)
	}
	return wf
}

// A person's own workflow posts as its person, in a channel and in their
// direct conversation, each message marked as the workflow's; no account
// is made, its run belongs to the person, and its own post starts it not
// again.
func TestAPersonsWorkflowPostsAsThemMarkedAsAutomation(t *testing.T) {
	w := newWorld(t)
	direct := uuid.NewV7()
	w.chat.members[direct] = map[uuid.UUID]chat.Role{w.owner: chat.RoleMember, w.member: chat.RoleMember}
	w.chat.kinds = map[uuid.UUID]chat.Kind{direct: chat.KindDirect}
	wf := w.own(`{"trigger":{"kind":"message","place":"` + w.channel.String() + `","words":["standup"]},"steps":[
	  {"id":"say","kind":"post","place":"` + w.channel.String() + `","text":"Standup in 5","thread":"none"},
	  {"id":"me","kind":"post","place":"` + direct.String() + `","text":"Noted.","thread":"none"}]}`)
	msg := w.chat.message(w.channel, w.member, "standup?", identity.KindPerson)
	if err := w.runs.MessagePosted(context.Background(), w.channel, msg); err != nil {
		t.Fatal(err)
	}
	w.work()
	posts := w.chat.posted()
	if len(posts) != 2 {
		t.Fatalf("posts %+v", posts)
	}
	for _, p := range posts {
		if p.author != w.owner || p.automation == nil || p.automation.WorkflowID != wf.ID || p.automation.Name != "Mine" {
			t.Errorf("post %+v: want the owner's, marked as the workflow's", p)
		}
	}
	if posts[1].channel != direct {
		t.Errorf("the second post went to %v, want the direct conversation", posts[1].channel)
	}
	if stored, _ := w.store.Workflow(context.Background(), wf.ID); stored.AccountID != (uuid.UUID{}) {
		t.Errorf("an account was made: %v", stored.AccountID)
	}
	all, _, err := w.runs.List(w.as(w.owner), wf.ID, uuid.UUID{}, 10)
	if err != nil || len(all) != 1 || all[0].PersonID != w.owner || all[0].ChannelID != (uuid.UUID{}) || all[0].State != workflows.RunSucceeded {
		t.Fatalf("runs %+v %v", all, err)
	}
	// Its own post says standup too, and starts nothing.
	if err := w.runs.MessagePosted(context.Background(), w.channel, posts[0].id); err != nil {
		t.Fatal(err)
	}
	w.work()
	if again, _, _ := w.runs.List(w.as(w.owner), wf.ID, uuid.UUID{}, 10); len(again) != 1 {
		t.Errorf("its own post started %d runs", len(again)-1)
	}
	if _, _, err := w.runs.List(w.as(w.member), wf.ID, uuid.UUID{}, 10); err == nil {
		t.Error("another person read its runs")
	}
}

// A person's own workflow's agent step is paid by their personal side
// and reads the channel it names as them; its reminder for its person is
// set by that person.
func TestAPersonsWorkflowIsPaidByThemAndRemindsThem(t *testing.T) {
	w := newWorld(t)
	w.chat.join(w.channel, w.bot)
	wf := w.own(`{"trigger":{"kind":"command"},"steps":[
	  {"id":"ask","kind":"agent","place":"` + w.channel.String() + `",
	  "reads":"` + w.channel.String() + `","agentId":"` + w.bot.String() + `","instruction":"Sum up."},
	  {"id":"r","kind":"remind","personId":"` + w.owner.String() + `","text":"Read it"}]}`)
	started, err := w.runs.Start(w.as(w.owner), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	woken := w.chat.woken()
	if len(woken) != 1 || !woken[0].Wake.Personal || woken[0].Wake.BilledChannelID != (uuid.UUID{}) || woken[0].For != w.owner ||
		woken[0].Wake.ScopeID != w.channel {
		t.Fatalf("wakes %+v", woken)
	}
	w.chat.closeAnswer(woken[0].ReplyID, "Summed up.", "")
	if err := w.runs.AnswerChanged(context.Background(), woken[0].ReplyID); err != nil {
		t.Fatal(err)
	}
	w.work()
	set := w.reminders.all()
	if len(set) != 1 || set[0].UserID != w.owner || set[0].SetBy != w.owner {
		t.Errorf("reminders %+v", set)
	}
	if d := w.run(started.ID); d.State != workflows.RunSucceeded {
		t.Errorf("run %+v", d)
	}
}

// While the policy turns people's own workflows off, none starts: not by
// its person, not on a message.
func TestAPersonsWorkflowRunsNotWhileThePolicyTurnsThemOff(t *testing.T) {
	w := newWorld(t)
	command := w.own(`{"trigger":{"kind":"command"},"steps":[{"id":"say","kind":"post","place":"` + w.channel.String() + `","text":"Hi"}]}`)
	heard, err := w.defs.Create(w.as(w.owner), workflows.Request{Scope: workflows.ScopePerson, Name: "Heard", Definition: []byte(
		`{"trigger":{"kind":"message","place":"` + w.channel.String() + `"},"steps":[{"id":"say","kind":"post","place":"` +
			w.channel.String() + `","text":"Heard"}]}`)})
	if err != nil {
		t.Fatal(err)
	}
	w.policy(func(p *workflows.Policy) { p.PersonWorkflows = false })
	_, err = w.runs.Start(w.as(w.owner), command.ID, "")
	if !errors.Is(err, workflows.ErrForbidden) {
		t.Errorf("started while off: %v", err)
	}
	msg := w.chat.message(w.channel, w.member, "hello", identity.KindPerson)
	if err := w.runs.MessagePosted(context.Background(), w.channel, msg); err != nil {
		t.Fatal(err)
	}
	w.work()
	if runs, _, _ := w.runs.List(w.as(w.owner), heard.ID, uuid.UUID{}, 10); len(runs) != 0 {
		t.Errorf("a message started %d runs while off", len(runs))
	}
}

// startOwn starts the owner's own workflow with def and works its jobs:
// the run waits, and its message is the last post.
func (w *world) startOwn(def string) (runs.Detail, uuid.UUID) {
	w.t.Helper()
	wf, err := w.defs.Create(w.as(w.owner), workflows.Request{Scope: workflows.ScopePerson, Name: uuid.NewV7().String()[24:], Definition: []byte(def)})
	if err != nil {
		w.t.Fatal(err)
	}
	started, err := w.runs.Start(w.as(w.owner), wf.ID, "")
	if err != nil {
		w.t.Fatal(err)
	}
	w.work()
	posts := w.chat.posted()
	if d := w.run(started.ID); d.State != workflows.RunWaiting || len(posts) == 0 {
		w.t.Fatalf("run %s %s, posts %+v; want it waiting", d.State, d.Error, posts)
	}
	return started, posts[len(posts)-1].id
}

// A person's own workflow posts its asks and polls as its person, who
// has no account: a cancel closes them as the person, and Activity names
// the person as the one who asks.
func TestAPersonsAskAndPollCloseOnCancel(t *testing.T) {
	w := newWorld(t)
	place := w.channel.String()
	run, ask := w.startOwn(`{"trigger":{"kind":"command"},"steps":[{"id":"q","kind":"ask","place":"` + place +
		`","people":["` + w.member.String() + `"],"question":"Ship it?","actions":["Yes","No"]}]}`)
	asked, err := w.store.AskedOf(context.Background(), w.member, uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(asked) != 1 || asked[0].AccountID != w.owner {
		t.Errorf("asked %+v %v; want the person as the one who asks", asked, err)
	}
	if _, err := w.runs.Cancel(w.as(w.owner), run.ID); err != nil {
		t.Fatal(err)
	}
	if !w.chat.askOf(ask).closed {
		t.Error("the ask's buttons stay open")
	}
	run, poll := w.startOwn(`{"trigger":{"kind":"command"},"steps":[{"id":"p","kind":"poll","place":"` + place +
		`","question":"Where?","options":["Pizza","Sushi"]}]}`)
	if _, err := w.runs.Cancel(w.as(w.owner), run.ID); err != nil {
		t.Fatal(err)
	}
	if w.chat.pollOf(poll).closed == nil {
		t.Error("the poll stays open")
	}
}
