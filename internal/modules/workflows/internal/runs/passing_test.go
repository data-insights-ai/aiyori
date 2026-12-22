// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// A lookup of the owner that fails, as while the database restarts, is no
// lost owner: the job, the event and the round come again, and none
// pauses the workflow or drops what started it.
func TestAFailedLookupOfTheOwnerPasses(t *testing.T) {
	t.Run("a step", aStepWaits)
	t.Run("a message", aMessageWaits)
	t.Run("a schedule", aScheduleWaits)
}

func aStepWaits(t *testing.T) {
	w := newWorld(t)
	wf := w.create(commandPost)
	d, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.store.Enqueued()
	w.accounts.fails = 1
	if err := w.runs.Advance(t.Context(), d.ID); err == nil {
		t.Error("the job did not ask to run again")
	}
	if err := w.runs.Advance(t.Context(), d.ID); err != nil {
		t.Fatal(err)
	}
	w.work()
	if got := w.run(d.ID); got.State != workflows.RunSucceeded {
		t.Errorf("run %s %s", got.State, got.Error)
	}
}

func aMessageWaits(t *testing.T) {
	w := newWorld(t)
	w.create(`{"trigger":{"kind":"message"},"steps":[{"id":"p","kind":"post","text":"hi"}]}`)
	m := w.chat.message(w.channel, w.member, "x", identity.KindPerson)
	w.accounts.fails = 1
	if err := w.runs.MessagePosted(t.Context(), w.channel, m); err == nil {
		t.Error("the event was done with")
	}
	if err := w.runs.MessagePosted(t.Context(), w.channel, m); err != nil {
		t.Fatal(err)
	}
	w.work()
	if n := len(w.chat.posted()); n != 1 {
		t.Errorf("posted %d", n)
	}
}

func aScheduleWaits(t *testing.T) {
	w := newWorld(t)
	w.create(`{"trigger":{"kind":"schedule","times":["10:00"],"timeZone":"UTC"},"steps":[{"id":"p","kind":"post","text":"daily"}]}`)
	if err := w.runs.Round(t.Context()); err != nil { // sets the first time
		t.Fatal(err)
	}
	w.now = w.now.Add(time.Hour)
	w.accounts.fails = 1
	if err := w.runs.Round(t.Context()); err == nil {
		t.Error("the round said nothing")
	}
	if err := w.runs.Round(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.work()
	if n := len(w.chat.posted()); n != 1 {
		t.Errorf("posted %d", n)
	}
}
