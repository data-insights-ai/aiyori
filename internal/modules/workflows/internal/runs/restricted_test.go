// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// revenue fills a data set with what came in and starts another workflow
// with it.
func revenue(next uuid.UUID) string {
	return `{"trigger":{"kind":"webhook"},"steps":[
	  {"id":"fill","kind":"dataset","dataSet":"` + dataSetID + `","cells":{"open":"{{trigger.body.total}}"}},
	  {"id":"go","kind":"start","workflowId":"` + next.String() + `","text":"revenue {{trigger.body.total}}"}]}`
}

// A run that another started keeps what that one read from who may not
// read it there, however many runs lie between; also once the first is
// gone, when nobody knows any more who might.
func TestAStartedRunHidesWhatItsStarterHides(t *testing.T) {
	w := newWorld(t)
	w.sets.answer = datasets.Filled{Rows: 1}
	last := w.create(child)
	middle := w.create(passing("middle", last.ID, "again {{trigger.text}}"))
	first := w.create(revenue(middle.ID))
	const twice = 2
	for range twice {
		w.received(first, `{"total":"48000"}`)
	}
	for _, wf := range []workflows.Workflow{middle, last} {
		w.wantData(w.as(w.owner), wf, twice, true)
	}
	w.sets.unread = []uuid.UUID{w.owner}
	for _, wf := range []workflows.Workflow{first, middle, last} {
		w.wantData(w.as(w.owner), wf, twice, false)
	}
	// A page asks once for all the runs of a version, not for each.
	w.sets.asked = 0
	if _, _, err := w.runs.List(w.as(w.owner), last.ID, uuid.UUID{}, 10); err != nil || w.sets.asked != 1 {
		t.Errorf("a page of %d runs asked %d times who reads them: %v", twice, w.sets.asked, err)
	}
	w.sets.unread = nil
	if err := w.defs.Delete(w.as(w.owner), first.ID); err != nil {
		t.Fatal(err)
	}
	for _, wf := range []workflows.Workflow{middle, last} {
		w.wantData(w.as(w.owner), wf, twice, false)
	}
}

// wantData checks that wf has n runs and whether the caller gets their
// data, in the list and one by one.
func (w *world) wantData(ctx context.Context, wf workflows.Workflow, n int, want bool) {
	w.t.Helper()
	list, _, err := w.runs.List(ctx, wf.ID, uuid.UUID{}, 10)
	if err != nil || len(list) != n {
		w.t.Fatalf("runs %+v, %v; want %d", list, err, n)
	}
	for _, r := range list {
		got, err := w.runs.Get(ctx, r.ID)
		if err != nil {
			w.t.Fatal(err)
		}
		if (r.Data != nil) != want || (got.Data != nil) != want {
			w.t.Errorf("%s: listed with %v, alone with %v; want data: %v", wf.Name, r.Data, got.Data, want)
		}
	}
}
