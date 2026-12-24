// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/history"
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

// orders fills a data set with what came in and has a tool order it.
var orders = `{"trigger":{"kind":"webhook"},"steps":[
  {"id":"fill","kind":"dataset","dataSet":"` + dataSetID + `","cells":{"open":"{{trigger.body.total}}"}},
  {"id":"c","kind":"connector","connectorId":"` + ticketTool.String() + `","tool":"order","input":{"amount":"{{trigger.body.total}}"}}]}`

var ordering = fmt.Sprintf(`{"trigger":{"kind":"command","command":"order"},"steps":[
  {"id":"c","kind":"connector","connectorId":%q,"tool":"order","input":{"amount":"{{trigger.text}}"}}]}`, ticketTool)

// restricted is a world whose data set not everyone in the channel reads
// and whose tools ask for each call.
func restricted(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	w.sets.answer, w.sets.restricted = datasets.Filled{Rows: 1}, true
	w.tools.next = []connectors.CallQuestion{{Group: "mail", Guarded: true, Digest: "one", Recipients: []string{"48000@example.com"}}}
	return w
}

// The question before a call leaves out what a run holds that not everyone
// in the channel may read, and leads to the run, which shows whoever
// decides what goes out; not another owner outside the readers.
func TestAQuestionShowsNoRestrictedValue(t *testing.T) {
	for name, flow := range map[string]func(w *world) (first, asks workflows.Workflow){
		"of its own run": func(w *world) (first, asks workflows.Workflow) {
			wf := w.create(orders)
			return wf, wf
		},
		"of the run that started it": func(w *world) (first, asks workflows.Workflow) {
			asks = w.create(ordering)
			return w.create(revenue(asks.ID)), asks
		},
	} {
		w := restricted(t)
		first, asks := flow(w)
		w.received(first, `{"total":"48000"}`)
		w.wantRun(asks, workflows.RunWaiting)
		posts := w.chat.posted()
		if len(posts) != 1 || strings.Contains(posts[0].text, "48000") || !strings.Contains(posts[0].text, "`order`") {
			t.Fatalf("%s: posts %+v", name, posts)
		}
		run := w.onlyRun(asks).ID
		if link := "/channels/" + w.channel.String() + "/details/workflows?run=" + run.String(); !strings.Contains(posts[0].text, link) {
			t.Errorf("%s: %s; want the link %s", name, posts[0].text, link)
		}
		var calls []history.AskedCall
		for _, c := range w.run(run).Asked {
			calls = append(calls, c)
		}
		if len(calls) != 1 || !strings.Contains(calls[0].Input, "48000") || len(calls[0].Recipients) != 1 || calls[0].MessageID != posts[0].id {
			t.Errorf("%s: the owner sees %+v in the run", name, calls)
		}
		w.chat.members[w.channel][w.other], w.sets.unread = chat.RoleOwner, []uuid.UUID{w.other}
		if d, err := w.runs.Get(w.as(w.other), run); err != nil || d.Asked != nil || d.Data != nil {
			t.Errorf("%s: another owner sees %+v, %v", name, d, err)
		}
		w.answers(posts[0].id, w.owner, "a1")
		w.wantRun(asks, workflows.RunSucceeded)
		if d := w.run(run); len(d.Asked) != 0 {
			t.Errorf("%s: after the yes the run still shows %+v", name, d.Asked)
		}
	}
}

// Nobody is asked for a yes to values they may not read.
func TestNobodyAllowsACallBlind(t *testing.T) {
	w := restricted(t)
	w.sets.unread = []uuid.UUID{w.owner}
	wf := w.create(orders)
	w.received(wf, `{"total":"48000"}`)
	r := w.onlyRun(wf)
	if asked := r.Steps[len(r.Steps)-1]; r.State != workflows.RunFailed || asked.Error != workflows.ErrorInputRestricted {
		t.Errorf("run %s, its step %+v", r.State, asked)
	}
	if len(w.chat.posted()) != 0 || len(w.tools.allowed) != 0 {
		t.Errorf("posts %+v, allowed %v", w.chat.posted(), w.tools.allowed)
	}
}

// Where everyone may read what the run filled, the question shows it.
func TestAQuestionShowsWhatEveryoneReads(t *testing.T) {
	w := restricted(t)
	w.sets.restricted = false
	w.received(w.create(orders), `{"total":"48000"}`)
	if posts := w.chat.posted(); len(posts) != 1 || !strings.Contains(posts[0].text, `"amount": "48000"`) {
		t.Errorf("posts %+v", posts)
	}
}

// The call may quote what stands where it is asked, so the run shows it
// only to who reads its question there.
func TestARunShowsACallOnlyToWhoReadsItsQuestion(t *testing.T) {
	w := restricted(t)
	w.sets.restricted = false
	w.chat.members[w.channel][w.other] = chat.RoleOwner
	wf := w.create(strings.Replace(ordering, `"tool":"order"`, `"tool":"order","place":"`+w.second.String()+`"`, 1))
	w.typed(wf, "48000")
	w.wantRun(wf, workflows.RunWaiting)
	id := w.onlyRun(wf).ID
	if d := w.run(id); len(d.Asked) != 1 {
		t.Errorf("who decides sees %+v", d.Asked)
	}
	d, err := w.runs.Get(w.as(w.other), id)
	if err != nil || d.Data == nil || len(d.Asked) != 0 {
		t.Errorf("an owner outside the place sees %+v of %+v, %v", d.Asked, d.Data, err)
	}
}

// A run that filled nothing hides nothing from the ones it started, gone
// or not: the call it led to goes out, and their history stays.
func TestAStarterWithoutDataSetsHidesNothingOnceDeleted(t *testing.T) {
	w := restricted(t)
	asks := w.create(ordering)
	first := w.create(passing("first", asks.ID, "{{trigger.text}}"))
	w.typed(first, "48000")
	w.wantRun(asks, workflows.RunWaiting)
	if err := w.defs.Delete(w.as(w.owner), first.ID); err != nil {
		t.Fatal(err)
	}
	w.answers(w.chat.posted()[0].id, w.owner, "a1")
	w.wantRun(asks, workflows.RunSucceeded)
	w.wantData(w.as(w.owner), asks, 1, true)
}

// Nor does a deleted run between take away what the first one hides.
func TestARestrictedStarterStillHidesPastADeletedOne(t *testing.T) {
	w := newWorld(t)
	w.sets.answer = datasets.Filled{Rows: 1}
	last := w.create(child)
	middle := w.create(passing("middle", last.ID, "{{trigger.text}}"))
	w.received(w.create(revenue(middle.ID)), `{"total":"48000"}`)
	if err := w.defs.Delete(w.as(w.owner), middle.ID); err != nil {
		t.Fatal(err)
	}
	w.wantData(w.as(w.owner), last, 1, true)
	w.sets.unread = []uuid.UUID{w.owner}
	w.wantData(w.as(w.owner), last, 1, false)
}
