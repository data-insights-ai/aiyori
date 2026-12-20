// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// askThen is an ask of people with two actions, and a post of its result.
func askThen(people, extra string) string {
	return `{"trigger":{"kind":"command","command":"ship"},"steps":[
	  {"id":"q","kind":"ask","people":[` + people + `],"question":"Ship it?","actions":["Yes","No"]` + extra + `},
	  {"id":"say","kind":"post","text":"{{steps.q.action}} by {{steps.q.answeredBy}}, timed out {{steps.q.timedOut}}"}]}`
}

func quoted(ids ...uuid.UUID) string {
	out := ""
	for i, id := range ids {
		if i > 0 {
			out += ","
		}
		out += `"` + id.String() + `"`
	}
	return out
}

// startAsk starts the workflow and works its jobs: the run waits, and the
// ask's message is the first post.
func (w *world) startAsk(def string) (uuid.UUID, uuid.UUID) {
	w.t.Helper()
	wf := w.create(def)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		w.t.Fatal(err)
	}
	w.work()
	posts := w.chat.posted()
	if d := w.run(started.ID); d.State != workflows.RunWaiting || len(posts) != 1 {
		w.t.Fatalf("after the ask: run %s %s, posts %+v; want it waiting", d.State, d.Error, posts)
	}
	return started.ID, posts[0].id
}

// An ask posts its question with a button per action to the people it
// names and waits; the first answer wakes the run, which closes the
// buttons and goes on with who answered and with which action.
func TestAnAskWaitsForTheFirstAnswer(t *testing.T) {
	w := newWorld(t)
	run, msg := w.startAsk(askThen(`"{{trigger.person}}"`, ""))
	ask := w.chat.askOf(msg)
	if !slices.Equal(ask.ui.People, []uuid.UUID{w.member}) || ask.ui.PerPerson || len(ask.ui.UI.Components) != 3 {
		t.Fatalf("buttons %+v", ask.ui)
	}
	if w.chat.answer(msg, w.owner, "a1", w.now) {
		t.Fatal("someone the ask does not name answered")
	}
	if !w.chat.answer(msg, w.member, "a2", w.now) {
		t.Fatal("the member could not answer")
	}
	if err := w.runs.Answered(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	w.work()
	posts := w.chat.posted()
	if d := w.run(run); d.State != workflows.RunSucceeded || len(posts) != 2 {
		t.Fatalf("run %s %s, posts %+v", d.State, d.Error, posts)
	}
	if want := "No by <@" + w.member.String() + ">, timed out false"; posts[1].text != want {
		t.Errorf("text %q, want %q", posts[1].text, want)
	}
	if !w.chat.askOf(msg).closed {
		t.Error("the buttons stay open")
	}
}

// With mode all an ask waits for everyone it names; past remindMinutes
// those who have not answered are reminded of it, once, and at its
// deadline it goes on as timed out with the answers it has.
func TestAnAskOfEveryoneRemindsAndTimesOut(t *testing.T) {
	w := newWorld(t)
	start := w.now
	run, msg := w.startAsk(askThen(quoted(w.owner, w.member), `,"mode":"all","remindMinutes":60,"deadlineMinutes":120`))
	if !w.chat.answer(msg, w.member, "a1", w.now.Add(time.Minute)) {
		t.Fatal("the member could not answer")
	}
	if err := w.runs.Answered(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(run); d.State != workflows.RunWaiting || len(w.reminders.all()) != 0 {
		t.Fatalf("after one of two answers: run %s, reminders %+v; want it waiting, nobody reminded yet", d.State, w.reminders.all())
	}
	for _, at := range []time.Duration{60, 90} {
		w.now = start.Add(at * time.Minute)
		if err := w.runs.Round(context.Background()); err != nil {
			t.Fatal(err)
		}
		w.work()
	}
	// Woken once more before the deadline, it reminds nobody again.
	if err := w.runs.Answered(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	w.work()
	set := w.reminders.all()
	if len(set) != 1 || set[0].UserID != w.owner || set[0].MessageID != msg || w.reminders.calls != 1 {
		t.Fatalf("reminders %+v after %d calls; want the owner reminded of the ask once", set, w.reminders.calls)
	}
	w.now = start.Add(120 * time.Minute)
	if err := w.runs.Round(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.work()
	posts := w.chat.posted()
	if d := w.run(run); d.State != workflows.RunSucceeded || len(posts) != 2 {
		t.Fatalf("at the deadline: run %s %s, posts %+v", d.State, d.Error, posts)
	}
	if want := "Yes by <@" + w.member.String() + ">, timed out true"; posts[1].text != want {
		t.Errorf("text %q, want %q", posts[1].text, want)
	}
	if !w.chat.askOf(msg).closed {
		t.Error("the buttons stay open")
	}
}

// An answer that comes while the step reads the answers wakes nothing
// then (the run still runs), yet the step does not wait for the deadline:
// the wake refuses its move and it acts again.
func TestAnAnswerWhileTheStepActsIsNotLost(t *testing.T) {
	w := newWorld(t)
	wf := w.create(askThen(`"{{trigger.person}}"`, ""))
	w.chat.listing = func(msg uuid.UUID) {
		w.chat.answer(msg, w.member, "a1", w.now)
		if err := w.runs.Answered(context.Background(), msg); err != nil {
			t.Error(err)
		}
	}
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(started.ID); d.State != workflows.RunSucceeded {
		t.Errorf("run %s %s; want it on at once", d.State, d.Error)
	}
}

// A person the ask names who does not read its place fails the step.
func TestAnAskOfSomeoneOutsideThePlaceFails(t *testing.T) {
	w := newWorld(t)
	wf := w.create(askThen(quoted(w.other), ""))
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(started.ID); d.State != workflows.RunFailed || d.Error != workflows.ErrorStepFailed || len(w.chat.posted()) != 0 {
		t.Errorf("run %s %s, posts %+v", d.State, d.Error, w.chat.posted())
	}
}

// With mode all the run goes on once everyone answered, with the earliest
// answer, whatever order chat lists the answers in.
func TestAnAskOfEveryoneGoesOnWithTheFirstAnswer(t *testing.T) {
	w := newWorld(t)
	run, msg := w.startAsk(askThen(quoted(w.owner, w.member), `,"mode":"all"`))
	// The owner answers later, but chat lists the owner's answer first.
	w.chat.answer(msg, w.owner, "a1", w.now.Add(2*time.Minute))
	w.chat.answer(msg, w.member, "a2", w.now.Add(time.Minute))
	if err := w.runs.Answered(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	w.work()
	posts := w.chat.posted()
	if d := w.run(run); d.State != workflows.RunSucceeded || len(posts) != 2 {
		t.Fatalf("run %s %s, posts %+v", d.State, d.Error, posts)
	}
	if want := "No by <@" + w.member.String() + ">, timed out false"; posts[1].text != want {
		t.Errorf("text %q, want %q", posts[1].text, want)
	}
}

// A workflow deleted while a hold keeps its waiting run ends the run as
// canceled, and its retirement closes the ask's buttons before it
// disables the account that posted them.
func TestADeletedWorkflowsHeldAskCloses(t *testing.T) {
	w := newWorld(t)
	run, msg := w.startAsk(askThen(`"{{trigger.person}}"`, ""))
	r, err := w.store.Run(context.Background(), run)
	if err != nil {
		t.Fatal(err)
	}
	w.held.Channels = []uuid.UUID{w.channel}
	if err := w.defs.Delete(w.as(w.owner), r.WorkflowID); err != nil {
		t.Fatal(err)
	}
	if r, err := w.store.Run(context.Background(), run); err != nil || r.State != workflows.RunCanceled {
		t.Fatalf("the held run: %+v %v", r, err)
	}
	retired := w.store.Retired()
	if len(retired) != 1 {
		t.Fatalf("retired %v", retired)
	}
	if err := w.runs.Retire(context.Background(), retired[0].AccountID, retired[0].WorkflowID); err != nil {
		t.Fatal(err)
	}
	if !w.chat.askOf(msg).closed || !w.accounts.isDisabled(retired[0].AccountID) {
		t.Errorf("closed %v, account disabled %v", w.chat.askOf(msg).closed, w.accounts.isDisabled(retired[0].AccountID))
	}
}
