// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// nagging posts a message with a button, reminds every 30 minutes until
// it is pressed, and says how it ended.
func nagging(extra string) string {
	return `{"trigger":{"kind":"command","command":"nag"},"steps":[
	  {"id":"ask","kind":"post","text":"Backup changed?","buttons":["Done"]},
	  {"id":"again","kind":"repeat","everyMinutes":30,"untilPressed":"{{steps.ask.message}}"` + extra + `,"do":[
	    {"id":"nag","kind":"post","text":"Still open"}]},
	  {"id":"say","kind":"post","text":"{{steps.again.endedBy}} after {{steps.again.rounds}}"}]}`
}

// startAs starts the workflow's command as the member and works its jobs.
func (w *world) startAs(wf workflows.Workflow) uuid.UUID {
	w.t.Helper()
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		w.t.Fatal(err)
	}
	w.work()
	return started.ID
}

// later moves the clock by d and runs a round and its jobs.
func (w *world) later(d time.Duration) {
	w.t.Helper()
	w.now = w.now.Add(d)
	if err := w.runs.Round(context.Background()); err != nil {
		w.t.Fatal(err)
	}
	w.work()
}

// texts are the texts posted, in order.
func (w *world) texts() []string {
	var out []string
	for _, p := range w.chat.posted() {
		out = append(out, p.text)
	}
	return out
}

func (w *world) lastText() string {
	w.t.Helper()
	all := w.texts()
	if len(all) == 0 {
		w.t.Fatal("nothing was posted")
	}
	return all[len(all)-1]
}

// Its rounds start every 30 minutes, the first at once, and a press ends
// it at once, without another round.
func TestARepeatGoesOnUntilTheButtonIsPressed(t *testing.T) {
	w := newWorld(t)
	id := w.startAs(w.create(nagging("")))
	if d := w.run(id); d.State != workflows.RunWaiting || len(w.texts()) != 2 {
		t.Fatalf("after the first round: %s %s, %v", d.State, d.Error, w.texts())
	}
	w.later(29 * time.Minute)
	if len(w.texts()) != 2 {
		t.Fatalf("before its time: %v", w.texts())
	}
	w.later(time.Minute)
	if len(w.texts()) != 3 {
		t.Fatalf("after the second round: %v", w.texts())
	}
	asked := w.chat.posted()[0].id
	if !w.chat.answer(asked, w.member, "a1", w.now) {
		t.Fatal("the member could not press")
	}
	if err := w.runs.Pressed(context.Background(), asked); err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(id); d.State != workflows.RunSucceeded || w.lastText() != "pressed after 2" || len(w.texts()) != 4 {
		t.Errorf("after the press: %s %s, %v", d.State, d.Error, w.texts())
	}
}

// Without a press it ends by its rounds or its time, whichever is first.
func TestARepeatIsBounded(t *testing.T) {
	cases := map[string]struct{ extra, last string }{
		"rounds": {`,"rounds":3`, "rounds after 3"},
		"time":   {`,"forMinutes":45`, "time after 2"},
		"always": {``, "rounds after 200"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			id := w.startAs(w.create(nagging(c.extra)))
			for range 210 {
				if w.run(id).State != workflows.RunWaiting {
					break
				}
				w.later(30 * time.Minute)
			}
			if d := w.run(id); d.State != workflows.RunSucceeded || w.lastText() != c.last {
				t.Errorf("%s %s, last %q; want %q", d.State, d.Error, w.lastText(), c.last)
			}
		})
	}
}

// firstClosed reports whether the first message's button is closed.
func (w *world) firstClosed() bool {
	first := w.chat.posted()[0].id
	w.chat.mu.Lock()
	defer w.chat.mu.Unlock()
	return w.chat.asks[first].closed
}

// Ended without a press, a repeat closes the button it waited for, but
// leaves it to a later one that waits for it too.
func TestARepeatClosesTheButtonNobodyPressed(t *testing.T) {
	w := newWorld(t)
	w.startAs(w.create(nagging(`,"rounds":2`)))
	if w.firstClosed() {
		t.Fatal("closed after the first round")
	}
	w.later(30 * time.Minute)
	w.later(30 * time.Minute)
	if !w.firstClosed() {
		t.Error("still open after the last round")
	}

	w = newWorld(t)
	later := `{"id":"later","kind":"repeat","everyMinutes":60,"untilPressed":"{{ steps.ask.message }}","do":[{"id":"nag2","kind":"post","text":"Really open"}]},
	  {"id":"say"`
	w.startAs(w.create(strings.Replace(nagging(`,"rounds":1`), `{"id":"say"`, later, 1)))
	w.later(30 * time.Minute)
	if w.lastText() != "Really open" || w.firstClosed() {
		t.Errorf("last %q, closed %t; want the second repeat waiting for the open button", w.lastText(), w.firstClosed())
	}
}

// A repeat ends before its next round once the entry the run is about is
// done.
func TestARepeatEndsWithItsEntry(t *testing.T) {
	w := newWorld(t)
	e := w.entry(memory.KindActionItem)
	entries := w.withEntries(e)
	w.create(`{"trigger":{"kind":"recordChanged","entryKind":"actionItem","change":"overdue","overdueMinutes":60},"steps":[
	  {"id":"again","kind":"repeat","everyMinutes":60,"untilDone":"{{trigger.entry}}","do":[{"id":"nag","kind":"post","text":"Still open"}]},
	  {"id":"say","kind":"post","text":"{{steps.again.endedBy}}"}]}`)
	w.later(61 * time.Minute)
	if len(w.texts()) != 1 {
		t.Fatalf("after the first round: %v", w.texts())
	}
	entries.entries[0].ClosedAt = w.now
	w.later(time.Hour)
	if w.lastText() != "done" || len(w.texts()) != 2 {
		t.Errorf("after the entry was done: %v", w.texts())
	}
}

// A run canceled in a round leaves nothing waiting.
func TestACanceledRepeatStops(t *testing.T) {
	w := newWorld(t)
	id := w.startAs(w.create(nagging("")))
	if _, err := w.runs.Cancel(w.as(w.owner), id); err != nil {
		t.Fatal(err)
	}
	w.later(time.Hour)
	if d := w.run(id); d.State != workflows.RunCanceled || len(w.texts()) != 2 {
		t.Errorf("%s, %v", d.State, w.texts())
	}
	for _, st := range w.run(id).Steps {
		if st.State == workflows.StepRunning {
			t.Errorf("step %s is still running", st.Path)
		}
	}
}

// The buttons a round posted close when the next begins, whose own take
// their place; the last round's stay.
func TestOnlyTheLastRoundsButtonsStayOpen(t *testing.T) {
	w := newWorld(t)
	w.startAs(w.create(`{"trigger":{"kind":"command","command":"nag"},"steps":[
	  {"id":"again","kind":"repeat","everyMinutes":30,"rounds":2,"do":[{"id":"nag","kind":"post","text":"Still open","buttons":["Done"]}]}]}`))
	w.later(30 * time.Minute)
	w.later(30 * time.Minute)
	posts := w.chat.posted()
	if len(posts) != 2 || !w.chat.askOf(posts[0].id).closed || w.chat.askOf(posts[1].id).closed {
		t.Errorf("posts %+v", posts)
	}
}
