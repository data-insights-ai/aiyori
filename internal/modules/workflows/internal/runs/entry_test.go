// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// An record step posts its text and proposes it to the channel's record,
// linked to that message, by the workflow's account for its owner, with
// the owner the trigger names; a job that runs again proposes once.
func TestAnEntryStepProposesAnEntryLinkedToItsMessage(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"command","command":"todo"},"steps":[
	  {"id":"item","kind":"record","entryKind":"actionItem","text":"Do: {{trigger.text}}","ownerId":"{{trigger.person}}"}]}`)
	store := &movesLost{Store: w.store, fails: 1}
	w.onStore(store)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "the release notes")
	if err != nil {
		t.Fatal(err)
	}
	w.workAgain()
	posts, entries := w.chat.posted(), w.record.all()
	if len(posts) != 1 || len(entries) != 1 {
		t.Fatalf("posts %+v, entries %+v; want one of each, however often the job ran", posts, entries)
	}
	if n := w.audit.count(audit.WorkflowStepActed); n != 1 {
		t.Errorf("the step was audited %d times; want once, with the move that kept it", n)
	}
	e := entries[0]
	if e.Kind != memory.KindActionItem || e.Text != "Do: the release notes" || e.MessageID != posts[0].id || e.OwnerID != w.member ||
		e.ProposedBy != posts[0].author || e.RequestedBy != w.owner || e.State != memory.StateProposed {
		t.Errorf("entry %+v", e)
	}
	if w.accounts.kinds[e.ProposedBy] != identity.KindService {
		t.Errorf("proposed by %v; want the workflow's account", e.ProposedBy)
	}
	d := w.run(started.ID)
	if d.State != workflows.RunSucceeded || d.Data["steps.item.entry"] != e.ID.String() || d.Data["steps.item.message"] != posts[0].id.String() {
		t.Errorf("run %+v", d)
	}
}

// An entry the record refuses fails the step.
func TestAnEntryTheRecordRefusesFailsTheStep(t *testing.T) {
	w := newWorld(t)
	wf := w.create(`{"trigger":{"kind":"command","command":"decide"},"steps":[
	  {"id":"d","kind":"record","entryKind":"decision","text":"We ship","ownerId":"{{trigger.person}}"}]}`)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(started.ID); d.State != workflows.RunFailed || d.Error != workflows.ErrorStepFailed || len(w.record.all()) != 0 {
		t.Errorf("run %s %s, entries %+v", d.State, d.Error, w.record.all())
	}
}
