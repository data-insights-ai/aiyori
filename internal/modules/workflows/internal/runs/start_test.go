// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// starting is a command that starts another workflow and says how it
// ended.
func starting(command string, id uuid.UUID, extra string) string {
	return fmt.Sprintf(`{"trigger":{"kind":"command","command":%q},"steps":[
	  {"id":"go","kind":"start","workflowId":%q,"text":"for {{trigger.person}}"%s},
	  {"id":"say","kind":"post","text":"outcome {{steps.go.outcome}}, timed out {{steps.go.timedOut}}"}]}`, command, id, extra)
}

const child = `{"trigger":{"kind":"command","command":"child"},"steps":[{"id":"p","kind":"post","text":"child {{trigger.text}}"}]}`

func TestAStartStepStartsAnotherWorkflow(t *testing.T) {
	w := newWorld(t)
	c := w.create(child)
	id := w.startAs(w.create(starting("parent", c.ID, `,"waitForEnd":true`)))
	if d := w.run(id); d.State != workflows.RunSucceeded {
		t.Fatalf("the run: %s %s, %v", d.State, d.Error, w.texts())
	}
	all := w.texts()
	if len(all) != 2 || !strings.HasPrefix(all[0], "child for") || all[1] != "outcome succeeded, timed out false" {
		t.Errorf("posted %v", all)
	}
	children := w.runsOf(c)
	if len(children) != 1 || children[0].Depth != 1 {
		t.Errorf("the started runs: %+v", children)
	}
}

func (w *world) runsOf(wf workflows.Workflow) []workflows.Run {
	w.t.Helper()
	out, err := w.store.Runs(w.t.Context(), wf.ID, uuid.UUID{}, uuid.UUID{}, 100)
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

// With wait and a deadline the step goes on without the started run,
// which stays open.
func TestAStartStepStopsWaitingAtItsDeadline(t *testing.T) {
	w := newWorld(t)
	c := w.create(`{"trigger":{"kind":"command","command":"child"},"steps":[{"id":"w","kind":"wait","minutes":600}]}`)
	id := w.startAs(w.create(starting("parent", c.ID, `,"waitForEnd":true,"deadlineMinutes":60`)))
	if d := w.run(id); d.State != workflows.RunWaiting {
		t.Fatalf("the run: %s %s", d.State, d.Error)
	}
	w.later(61 * time.Minute)
	if d := w.run(id); d.State != workflows.RunSucceeded || !strings.HasSuffix(w.lastText(), "timed out true") {
		t.Errorf("the run: %s %s, %v", d.State, d.Error, w.texts())
	}
	if r := w.runsOf(c)[0]; r.State != workflows.RunWaiting {
		t.Errorf("the started run: %s", r.State)
	}
}

// A workflow that is off, or whose trigger is no command any more, fails
// the step, not only the one gone.
func TestAStartStepFailsForAWorkflowThatIsOff(t *testing.T) {
	w := newWorld(t)
	c := w.create(child)
	p := w.create(starting("parent", c.ID, ""))
	if _, err := w.defs.Update(w.as(w.owner), c.ID, workflows.Change{Version: c.Version, Enabled: new(false)}); err != nil {
		t.Fatal(err)
	}
	if d := w.run(w.startAs(p)); d.State != workflows.RunFailed || len(w.runsOf(c)) != 0 {
		t.Errorf("the run: %s %s", d.State, d.Error)
	}
}

// Two workflows that start each other cannot be saved; where a change at
// the same moment stored a loop anyway, the depth of what runs cause ends
// it, and the last step says why.
func TestWorkflowsThatStartEachOtherEnd(t *testing.T) {
	w := newWorld(t)
	a := w.create(child)
	b := w.create(starting("back", a.ID, ""))
	loop := strings.ReplaceAll(starting("child", b.ID, ""), "{{trigger.person}}", "all")
	_, err := w.defs.Update(w.as(w.owner), a.ID, workflows.Change{Version: a.Version, Definition: []byte(loop)})
	var invalid *workflows.Invalid
	if !errors.As(err, &invalid) || invalid.Problems[0].Code != "startsItself" {
		t.Fatalf("saving the loop: %v", err)
	}
	stored := a
	stored.Version, stored.Definition = a.Version+1, []byte(loop)
	if err := w.store.Update(t.Context(), stored, a, true, w.owner, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	w.startAs(stored)
	pol, err := w.defs.Effective(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	all := append(w.runsOf(stored), w.runsOf(b)...)
	if len(all) != pol.Limits.RunDepth+1 {
		t.Fatalf("%d runs; want the depth %d and the first", len(all), pol.Limits.RunDepth)
	}
	tooDeep := 0
	for _, r := range all {
		for _, st := range w.run(r.ID).Steps {
			if st.Error == workflows.ErrorRunDepth {
				tooDeep++
			}
		}
	}
	if tooDeep != 1 {
		t.Errorf("%d steps failed for the depth; want the last one", tooDeep)
	}
}
