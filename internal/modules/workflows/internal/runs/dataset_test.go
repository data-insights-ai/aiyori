// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// fakeDataSets are the data sets the workflows fill.
type fakeDataSets struct {
	fills []datasets.Fill
	by    []uuid.UUID
	// answer is what the next fills do.
	answer  datasets.Filled
	refused error
	// connected are what each workflow fills, failed the workflows whose
	// run failed, unread the people who may not read a run.
	connected map[uuid.UUID][]uuid.UUID
	failed    []uuid.UUID
	unread    []uuid.UUID
	// restricted says not everyone in a channel reads what is filled.
	restricted bool
	// asked counts how often who reads the runs was asked.
	asked int
	// withdrawn are the steps whose write waits no more, began when the
	// failed runs did.
	withdrawn []uuid.UUID
	began     []time.Time
}

func (f *fakeDataSets) CheckFill(_ context.Context, _ uuid.UUID, columns []string) error {
	if slices.Contains(columns, "unknown") {
		return datasets.ErrInvalidInput
	}
	return nil
}

func (f *fakeDataSets) Connect(_ context.Context, workflowID uuid.UUID, ids []uuid.UUID) error {
	if f.connected == nil {
		f.connected = map[uuid.UUID][]uuid.UUID{}
	}
	f.connected[workflowID] = ids
	return nil
}

func (f *fakeDataSets) Disconnect(_ context.Context, workflowID uuid.UUID) error {
	delete(f.connected, workflowID)
	return nil
}

func (f *fakeDataSets) Fill(ctx context.Context, in datasets.Fill) (datasets.Filled, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return datasets.Filled{}, err
	}
	f.fills, f.by = append(f.fills, in), append(f.by, p.UserID)
	return f.answer, f.refused
}

func (f *fakeDataSets) RunFailed(_ context.Context, workflowID uuid.UUID, began time.Time) error {
	f.failed, f.began = append(f.failed, workflowID), append(f.began, began)
	return nil
}

func (f *fakeDataSets) Withdraw(_ context.Context, effectID uuid.UUID) error {
	f.withdrawn = append(f.withdrawn, effectID)
	return nil
}

func (f *fakeDataSets) ReadsRuns(ctx context.Context, workflowID uuid.UUID, ids []uuid.UUID) (time.Time, bool, error) {
	f.asked++
	p, err := identity.PrincipalFrom(ctx)
	return time.Time{}, len(ids) == 0 || workflowID != uuid.UUID{} && !slices.Contains(f.unread, p.UserID), err
}

func (f *fakeDataSets) PlaceReadsRuns(_ context.Context, _ uuid.UUID, ids []uuid.UUID, _ uuid.UUID) (time.Time, bool, error) {
	return time.Time{}, len(ids) == 0 || !f.restricted, nil
}

const dataSetID = "0199f2a0-0000-7000-8000-000000000001"

const oneRow = `{"trigger":{"kind":"webhook"},"steps":[
  {"id":"fill","kind":"dataset","dataSet":"` + dataSetID + `","cells":{"open":"{{trigger.body.open}}","from":"ERP"}},
  {"id":"tell","kind":"post","text":"{{steps.fill.rows}}"}]}`

// A webhook fills a data set as the workflow's owner; saving the workflow
// connects it and deleting it ends that.
func TestAWebhookFillsADataSet(t *testing.T) {
	w := newWorld(t)
	w.sets.answer = datasets.Filled{Rows: 1}
	wf := w.create(oneRow)
	id := uuid.MustParse(dataSetID)
	if !slices.Equal(w.sets.connected[wf.ID], []uuid.UUID{id}) {
		t.Errorf("connected %v", w.sets.connected)
	}
	w.received(wf, `{"open":12}`)
	want := []map[string]any{{"open": "12", "from": "ERP"}}
	if len(w.sets.fills) != 1 || !reflect.DeepEqual(w.sets.fills[0].Rows, want) || w.sets.fills[0].DataSetID != id ||
		w.sets.fills[0].WorkflowID != wf.ID || w.sets.fills[0].Propose || w.sets.by[0] != w.owner {
		t.Fatalf("fills %+v by %v", w.sets.fills, w.sets.by)
	}
	if r := w.onlyRun(wf); r.State != workflows.RunSucceeded || r.Data["steps.fill.rows"] != "1" {
		t.Errorf("run %s %v", r.State, r.Data)
	}
	if err := w.defs.Delete(w.as(w.owner), wf.ID); err != nil || len(w.sets.connected) != 0 {
		t.Errorf("deleted: %v, connected %v", err, w.sets.connected)
	}
}

// A list gives a row for each of its objects; what is no list of objects
// fails the step, and an empty one writes nothing.
func TestAListFillsARowForEachObject(t *testing.T) {
	const flow = `{"trigger":{"kind":"webhook"},"steps":[{"id":"fill","kind":"dataset","dataSet":"` + dataSetID + `",
	  "rows":"{{trigger.body.items}}","cells":{"queue":"{{row.name}}","open":"{{row.open}}","all":"{{trigger.body.all}}"}}]}`
	for name, c := range map[string]struct {
		body  string
		rows  []map[string]any
		state workflows.RunState
	}{
		"two": {`{"all":3,"items":[{"name":"a","open":1},{"name":"b","open":null}]}`, []map[string]any{
			{"queue": "a", "open": "1", "all": "3"}, {"queue": "b", "open": "", "all": "3"},
		}, workflows.RunSucceeded},
		"none":    {`{"items":[]}`, nil, workflows.RunSucceeded},
		"no list": {`{"items":"x"}`, nil, workflows.RunFailed},
	} {
		w := newWorld(t)
		wf := w.create(flow)
		w.received(wf, c.body)
		var rows []map[string]any
		if len(w.sets.fills) > 0 {
			rows = w.sets.fills[0].Rows
		}
		if r := w.onlyRun(wf); r.State != c.state || !reflect.DeepEqual(rows, c.rows) {
			t.Errorf("%s: run %s, rows %v", name, r.State, rows)
		}
	}
}

// A workflow that proposes waits for a person with its first write; the
// decision wakes the step, which writes under the same id.
func TestAFirstWriteWaitsForItsDecision(t *testing.T) {
	w := newWorld(t)
	wf := w.create(oneRow)
	propose := identity.AutonomyPropose
	if _, err := w.defs.Update(w.as(w.owner), wf.ID, workflows.Change{Version: 1, Autonomy: &propose}); err != nil {
		t.Fatal(err)
	}
	w.sets.answer = datasets.Filled{Waits: true}
	w.received(wf, `{"open":12}`)
	if r := w.onlyRun(wf); r.State != workflows.RunWaiting || !w.sets.fills[0].Propose {
		t.Fatalf("run %s, fill %+v", r.State, w.sets.fills[0])
	}
	w.sets.answer = datasets.Filled{Rows: 1}
	if err := w.runs.Decided(context.Background(), w.sets.fills[0].EffectID); err != nil {
		t.Fatal(err)
	}
	w.work()
	if r := w.onlyRun(wf); r.State != workflows.RunSucceeded || len(w.sets.fills) != 2 || w.sets.fills[1].EffectID != w.sets.fills[0].EffectID {
		t.Errorf("run %s, fills %+v", r.State, w.sets.fills)
	}
}

// A run that is canceled while its first write waits takes it back.
func TestACancelledRunTakesItsWriteBack(t *testing.T) {
	w := newWorld(t)
	wf := w.create(oneRow)
	w.sets.answer = datasets.Filled{Waits: true}
	w.received(wf, `{"open":12}`)
	if _, err := w.runs.Cancel(w.as(w.owner), w.onlyRun(wf).ID); err != nil {
		t.Fatal(err)
	}
	w.work()
	if want := []uuid.UUID{w.sets.fills[0].EffectID}; !slices.Equal(w.sets.withdrawn, want) {
		t.Errorf("withdrawn %v, want %v", w.sets.withdrawn, want)
	}
}

// A failed run is told to the data sets it fills with when it began: they
// tell whether it wrote before.
func TestAFailedRunIsToldToItsDataSets(t *testing.T) {
	w := newWorld(t)
	wf := w.create(oneRow)
	w.sets.refused = datasets.ErrDetached
	w.received(wf, `{"open":12}`)
	if r := w.onlyRun(wf); r.State != workflows.RunFailed || !slices.Equal(w.sets.failed, []uuid.UUID{wf.ID}) || !w.sets.began[0].Equal(r.CreatedAt) {
		t.Errorf("refused: run %s, told %v", r.State, w.sets.failed)
	}
	other := w.create(strings.Replace(ticketFlow, `{"id":"p","kind":"post","text":"{{steps.c.status}} {{steps.c.answer.id}}","thread":"none"}`,
		`{"id":"f","kind":"dataset","dataSet":"`+dataSetID+`","cells":{"open":"{{steps.c.answer.id}}"}}`, 1))
	w.received(other, `{"ticket":"1"}`)
	call := w.integrations.Calls()[0].ID
	w.integrations.Settle(call, integrations.CallOutcome{Error: "status 500"})
	if err := w.runs.Delivered(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	w.work()
	if r := w.onlyRun(other); r.State != workflows.RunFailed || !slices.Equal(w.sets.failed, []uuid.UUID{wf.ID, other.ID}) {
		t.Errorf("its source failed: run %s, told %v", r.State, w.sets.failed)
	}
}

// A manager who may not read what a run wrote sees the run, not its data.
func TestAManagerOutsideTheReadersSeesNoRunData(t *testing.T) {
	w := newWorld(t)
	w.sets.answer = datasets.Filled{Rows: 1}
	wf := w.create(oneRow)
	w.received(wf, `{"open":12}`)
	w.sets.unread = []uuid.UUID{w.owner}
	if r := w.onlyRun(wf); r.State != workflows.RunSucceeded || r.Data != nil || len(r.Steps) != 2 {
		t.Errorf("run %+v", r)
	}
}

// A data set of an encrypted channel refuses the step, which fails once.
func TestADataSetStepFailsOnceInAnEncryptedChannel(t *testing.T) {
	w := newWorld(t)
	wf := w.create(oneRow)
	w.sets.refused = datasets.ErrConflict
	w.received(wf, `{"open":12}`)
	w.later(time.Hour)
	if r := w.onlyRun(wf); r.State != workflows.RunFailed || r.Steps[0].Error != workflows.ErrorStepFailed || len(w.sets.fills) != 1 {
		t.Errorf("run %+v, fills %+v", r, w.sets.fills)
	}
}
