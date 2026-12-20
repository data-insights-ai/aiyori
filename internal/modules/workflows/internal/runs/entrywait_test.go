// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// waitingEntry is a workflow that proposes, whose record step waits for
// its proposal's decision, and a post of the step's results.
const waitingEntry = `{"trigger":{"kind":"command","command":"decide"},"steps":[
  {"id":"e","kind":"record","entryKind":"decision","text":"We ship on Friday","wait":true,"deadlineMinutes":120},
  {"id":"say","kind":"post","text":"{{steps.e.decision}}, in effect {{steps.e.inEffect}}, timed out {{steps.e.timedOut}}"}]}`

// startWaiting starts a workflow that proposes with def and works its
// jobs: the run waits, and the record step's message is the first post.
func (w *world) startWaiting(def string) (uuid.UUID, uuid.UUID) {
	w.t.Helper()
	wf := w.create(def)
	if _, err := w.defs.Update(w.as(w.owner), wf.ID, workflows.Change{Version: 1, Autonomy: new(identity.AutonomyPropose)}); err != nil {
		w.t.Fatal(err)
	}
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		w.t.Fatal(err)
	}
	w.work()
	posts := w.chat.posted()
	if d := w.run(started.ID); d.State != workflows.RunWaiting || len(posts) != 1 || len(w.record.all()) != 1 {
		w.t.Fatalf("after the record step: run %s %s, posts %+v, entries %+v; want it waiting", d.State, d.Error, posts, w.record.all())
	}
	return started.ID, posts[0].id
}

// decided has the record decide the run's proposal and tells the engine,
// as memory's event does.
func (w *world) decided(msg uuid.UUID, accept bool) {
	w.t.Helper()
	w.record.decide(w.record.all()[0].ID, accept)
	if err := w.runs.Decided(context.Background(), msg); err != nil {
		w.t.Fatal(err)
	}
	w.work()
}

// said is the post that follows the record step, once the run ended.
func (w *world) said(run uuid.UUID) string {
	w.t.Helper()
	posts := w.chat.posted()
	if d := w.run(run); d.State != workflows.RunSucceeded || len(posts) != 2 {
		w.t.Fatalf("run %s %s, posts %+v; want it on after the step", d.State, d.Error, posts)
	}
	return posts[1].text
}

// A waiting record step goes on once a person accepts its proposal, with
// accepted, and the entry is in effect then; the step is audited once.
func TestAWaitingEntryStepResumesOnAccept(t *testing.T) {
	w := newWorld(t)
	run, msg := w.startWaiting(waitingEntry)
	if n := w.audit.count(audit.WorkflowStepActed); n != 0 {
		t.Errorf("audited %d times while it waits", n)
	}
	w.decided(msg, true)
	got := w.said(run)
	if want := "accepted, in effect true, timed out false"; got != want {
		t.Errorf("text %q, want %q", got, want)
	}
	if n := w.audit.count(audit.WorkflowStepActed); n != 2 {
		t.Errorf("audited %d times; want the record step and the post once each", n)
	}
	if len(w.record.proposals) != 1 {
		t.Errorf("proposed %d times; want once", len(w.record.proposals))
	}
}

// A waiting record step goes on once a person rejects its proposal, with
// rejected.
func TestAWaitingEntryStepResumesOnReject(t *testing.T) {
	w := newWorld(t)
	run, msg := w.startWaiting(waitingEntry)
	w.decided(msg, false)
	got := w.said(run)
	if want := "rejected, in effect false, timed out false"; got != want {
		t.Errorf("text %q, want %q", got, want)
	}
}

// A person who rejects the proposal while the step still acts (after it
// proposed, before its move to wait) makes the move fail, as the wake
// moves the run first; the job that acts again proposes under the same
// id and gets it back as rejected: the entry stays gone, and the step
// goes on with rejected.
func TestARejectionWhileTheStepActsStaysARejection(t *testing.T) {
	w := newWorld(t)
	wf := w.create(waitingEntry)
	if _, err := w.defs.Update(w.as(w.owner), wf.ID, workflows.Change{Version: 1, Autonomy: new(identity.AutonomyPropose)}); err != nil {
		t.Fatal(err)
	}
	w.record.proposed = func(e memory.Entry) {
		if e.Rejected {
			return
		}
		w.record.decide(e.ID, false)
		if err := w.runs.Decided(context.Background(), e.MessageID); err != nil {
			t.Error(err)
		}
	}
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if n := len(w.record.proposals); n != 2 {
		t.Fatalf("proposed %d times; want again by the job the wake enqueued", n)
	}
	if entries := w.record.all(); len(entries) != 0 {
		t.Errorf("entries %+v; want the rejected proposal gone", entries)
	}
	got := w.said(started.ID)
	if want := "rejected, in effect false, timed out false"; got != want {
		t.Errorf("text %q, want %q", got, want)
	}
}

// A proposal the record says is not the run's (a conflict) fails the
// waiting step instead of being asked again and again.
func TestAWaitingStepWhoseProposalIsNotItsRunsFails(t *testing.T) {
	w := newWorld(t)
	run, msg := w.startWaiting(waitingEntry)
	w.record.mu.Lock()
	for id, e := range w.record.entries {
		e.By.RunID = uuid.NewV7()
		w.record.entries[id] = e
	}
	w.record.mu.Unlock()
	if err := w.runs.Decided(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(run); d.State != workflows.RunFailed || d.Error != workflows.ErrorStepFailed {
		t.Errorf("run %s %s; want the step failed", d.State, d.Error)
	}
}

// A wake before the decision (memory's event of another change) keeps
// the step waiting; at its deadline it goes on as timed out, its proposal
// still open.
func TestAWaitingEntryStepResumesAtItsDeadline(t *testing.T) {
	w := newWorld(t)
	start := w.now
	run, msg := w.startWaiting(waitingEntry)
	w.now = start.Add(time.Hour)
	if err := w.runs.Decided(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(run); d.State != workflows.RunWaiting || !d.WaitUntil.Equal(start.Add(2*time.Hour)) {
		t.Fatalf("woken undecided: run %s until %v; want it waiting for its deadline", d.State, d.WaitUntil)
	}
	w.now = start.Add(2 * time.Hour)
	if err := w.runs.Round(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.work()
	got := w.said(run)
	if want := ", in effect false, timed out true"; got != want {
		t.Errorf("text %q, want %q", got, want)
	}
	// The step stopped waiting; the proposal stays for people to decide.
	if entries := w.record.all(); len(entries) != 1 || entries[0].State != memory.StateProposed {
		t.Errorf("entries %+v; want the proposal still open", entries)
	}
}

// An entry in effect does not wait, though its step is set to: the run
// goes on at once.
func TestAnEntryInEffectDoesNotWait(t *testing.T) {
	w := newWorld(t)
	wf := w.create(waitingEntry)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	got := w.said(started.ID)
	if want := ", in effect true, timed out "; got != want {
		t.Errorf("text %q, want %q", got, want)
	}
}

// A step that does not wait goes on past its proposal at once.
func TestAProposalOfAStepThatDoesNotWaitGoesOn(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"command","command":"decide"},"steps":[
	  {"id":"e","kind":"record","entryKind":"decision","text":"We ship on Friday"}]}`)
	if _, err := w.defs.Update(w.as(w.owner), wf.ID, workflows.Change{Version: 1, Autonomy: new(identity.AutonomyPropose)}); err != nil {
		t.Fatal(err)
	}
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(started.ID); d.State != workflows.RunSucceeded || d.Data["steps.e.inEffect"] != "false" {
		t.Errorf("run %s %s, data %v", d.State, d.Error, d.Data)
	}
}
