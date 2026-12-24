// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"fmt"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

func passing(command string, id uuid.UUID, text string) string {
	return fmt.Sprintf(`{"trigger":{"kind":"command","command":%q},"steps":[{"id":"go","kind":"start","workflowId":%q,"text":%q}]}`, command, id, text)
}

// erasedOf erases a person and says which of the store's runs still hold
// word or name them.
func (w *world) erasedOf(person uuid.UUID, word string, wfs ...workflows.Workflow) {
	w.t.Helper()
	if _, _, err := w.store.ErasePerson(w.t.Context(), person, w.now, workflowstest.NoHolds); err != nil {
		w.t.Fatal(err)
	}
	for _, wf := range wfs {
		for _, r := range w.runsOf(wf) {
			for k, v := range r.Data {
				if strings.Contains(v, word) || strings.Contains(v, person.String()) {
					w.t.Errorf("a run of %s keeps %s = %q after the erasure", wf.Name, k, v)
				}
			}
		}
	}
}

// What a person typed travels through workflows that start each other,
// and each run is found for that person and gives it to them alone.
func TestWhatAPersonTypedIsFoundInEveryRunItReaches(t *testing.T) {
	w := newWorld(t)
	last := w.create(child)
	middle := w.create(passing("middle", last.ID, "again {{trigger.text}}"))
	first := w.create(passing("first", middle.ID, "{{trigger.text}}"))
	if _, err := w.runs.Start(w.as(w.member), first.ID, "my secret"); err != nil {
		t.Fatal(err)
	}
	w.work()
	named, err := w.store.RunsOf(t.Context(), w.member)
	if err != nil || len(named) != 3 {
		t.Fatalf("the member's runs: %d, %v", len(named), err)
	}
	for _, r := range named {
		mine := r.Typed(w.member).Text
		owners := r.Typed(w.owner).Text
		if !strings.Contains(mine, "my secret") || owners != "" {
			t.Errorf("run at depth %d gives the member %q and the owner %q", r.Depth, mine, owners)
		}
	}
	w.erasedOf(w.member, "secret", first, middle, last)
}

// A text that quotes a step's result is nobody's alone, but is found for
// whoever typed a part of it and for whoever the step names.
func TestAMixedTextIsFoundForEveryoneItMayQuote(t *testing.T) {
	w := newWorld(t)
	last := w.create(child)
	first := w.create(fmt.Sprintf(`{"trigger":{"kind":"command","command":"first"},"steps":[
	  {"id":"q","kind":"ask","question":"Go?","actions":["Yes"],"people":[%q]},
	  {"id":"go","kind":"start","workflowId":%q,"text":"{{trigger.text}} {{steps.q.answeredBy}}"}]}`, w.owner, last.ID))
	if _, err := w.runs.Start(w.as(w.member), first.ID, "my secret"); err != nil {
		t.Fatal(err)
	}
	w.work()
	asked := w.chat.posted()[0].id
	if !w.chat.answer(asked, w.owner, "a1", w.now) {
		t.Fatal("the owner could not answer")
	}
	if err := w.runs.Answered(t.Context(), asked); err != nil {
		t.Fatal(err)
	}
	w.work()
	started := w.runsOf(last)
	if len(started) != 1 || !started[0].Involves(w.member) || !started[0].Involves(w.owner) {
		t.Fatalf("the started run: %+v", started)
	}
	if mine := started[0].Typed(w.member).Text; mine != "" {
		t.Errorf("a text others are quoted in is given to the member as theirs: %q", mine)
	}
	w.erasedOf(w.member, "secret", first, last)
}
