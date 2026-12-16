// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// A remind step sets a reminder for the person the trigger names, in the
// minutes it says from when the step started, set by the workflow's own
// account; a job that runs again sets it once.
func TestARemindStepRemindsThePersonTheTriggerNames(t *testing.T) {
	w := newWorld(t)
	w.create(`{"trigger":{"kind":"message","words":["later"]},"steps":[
	  {"id":"nudge","kind":"remind","personId":"{{trigger.author}}","text":"Follow up: {{trigger.text}}","inMinutes":60}]}`)
	store := &movesLost{Store: w.store, fails: 1}
	w.onStore(store)
	msg := w.chat.message(w.channel, w.member, "do it later", identity.KindPerson)
	if err := w.runs.MessagePosted(context.Background(), w.channel, msg); err != nil {
		t.Fatal(err)
	}
	// The job runs ten minutes later and again after its move was lost:
	// the reminder counts from when the step first started.
	w.now = w.now.Add(10 * time.Minute)
	start := w.now
	w.workAgain()
	set := w.reminders.all()
	if len(set) != 1 {
		t.Fatalf("reminders %+v; want one, however often the job ran", set)
	}
	r := set[0]
	if r.UserID != w.member || r.Text != "Follow up: do it later" || !r.RemindAt.Equal(start.Add(time.Hour)) {
		t.Errorf("reminder %+v", r)
	}
	if w.accounts.kinds[r.SetBy] != identity.KindService {
		t.Errorf("set by %v; want the workflow's account", r.SetBy)
	}
}

// A remind step does not reach a person outside the run's channel: the
// step fails and sets nothing.
func TestARemindStepRemindsNobodyOutsideTheChannel(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"command","command":"nudge"},"steps":[
	  {"id":"nudge","kind":"remind","personId":"` + w.other.String() + `","text":"hello"}]}`)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(started.ID); d.State != workflows.RunFailed || d.Error != workflows.ErrorStepFailed || len(w.reminders.all()) != 0 {
		t.Errorf("run %s %s, reminders %+v", d.State, d.Error, w.reminders.all())
	}
}
