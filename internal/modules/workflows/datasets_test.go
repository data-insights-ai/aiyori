// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// dataSets are the data sets the steps fill: one with the column open;
// every other is refused.
type dataSets struct {
	id        uuid.UUID
	connected map[uuid.UUID][]uuid.UUID
	// by are who saved what Connect was called for; broken fails it.
	by     []uuid.UUID
	broken error
}

func (d *dataSets) CheckFill(_ context.Context, id uuid.UUID, columns []string) error {
	if id != d.id {
		return datasets.ErrNotFound
	}
	if !slices.Equal(columns, []string{"open"}) {
		return datasets.ErrInvalidInput
	}
	return nil
}

func (d *dataSets) Connect(ctx context.Context, workflowID uuid.UUID, ids []uuid.UUID) error {
	if d.broken != nil {
		return d.broken
	}
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	d.by = append(d.by, p.UserID)
	if d.connected == nil {
		d.connected = map[uuid.UUID][]uuid.UUID{}
	}
	d.connected[workflowID] = ids
	return nil
}

func (d *dataSets) Disconnect(_ context.Context, workflowID uuid.UUID) error {
	if d.broken != nil {
		return d.broken
	}
	delete(d.connected, workflowID)
	return nil
}

func filling(id uuid.UUID, column string) string {
	return `{"trigger":{"kind":"schedule","everyMinutes":60},"steps":[
	  {"id":"fill","kind":"dataset","dataSet":"` + id.String() + `","cells":{"` + column + `":"1"}}]}`
}

func TestAStepFillsOnlyADataSetItsWriterMayWrite(t *testing.T) {
	w := newWorld(t)
	w.sets.id = uuid.NewV7()
	shared := w.request(filling(w.sets.id, "open"))
	shared.Scope, shared.ChannelID, shared.LabelID = workflows.ScopeWorkspace, uuid.UUID{}, w.customer
	for name, c := range map[string]struct {
		as   uuid.UUID
		r    workflows.Request
		want map[string]string
	}{
		"its own":                       {w.owner, w.request(filling(w.sets.id, "open")), map[string]string{}},
		"one it may not write":          {w.owner, w.request(filling(uuid.NewV7(), "open")), map[string]string{"/definition/steps/0/dataSet": "dataSet"}},
		"a column it does not have":     {w.owner, w.request(filling(w.sets.id, "closed")), map[string]string{"/definition/steps/0/cells": "dataSetCells"}},
		"a workspace workflow, unowned": {w.admin, shared, map[string]string{"/definition/steps/0/dataSet": "dataSet"}},
	} {
		v, err := w.s.Validate(w.as(c.as), c.r)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := map[string]string{}
		for _, p := range v.Problems {
			got[p.Path] = string(p.Code)
		}
		if !maps.Equal(got, c.want) {
			t.Errorf("%s: problems %v, want %v", name, got, c.want)
		}
	}
}

func TestAWorkflowIsConnectedToWhatItsNewestVersionFills(t *testing.T) {
	w := newWorld(t)
	w.sets.id = uuid.NewV7()
	ctx := w.as(w.owner)
	wf, err := w.s.Create(ctx, w.request(filling(w.sets.id, "open")))
	if err != nil || !slices.Equal(w.sets.connected[wf.ID], []uuid.UUID{w.sets.id}) {
		t.Fatalf("created: %v, connected %v", err, w.sets.connected)
	}
	if wf, err = w.s.Update(ctx, wf.ID, workflows.Change{Version: 1, Definition: []byte(w.welcome())}); err != nil {
		t.Fatal(err)
	}
	if got, ok := w.sets.connected[wf.ID]; !ok || len(got) != 0 {
		t.Errorf("a version without the step: connected %v", got)
	}
	if err := w.s.Delete(ctx, wf.ID); err != nil || len(w.sets.connected) != 0 {
		t.Errorf("deleted: %v, connected %v", err, w.sets.connected)
	}
}

// Switching another's workflow on makes it one's own, also without a new
// version: the data sets it fills learn of the new owner.
func TestANewOwnerIsToldToTheDataSets(t *testing.T) {
	w := newWorld(t)
	w.sets.id = uuid.NewV7()
	wf, err := w.s.Create(w.as(w.owner), w.request(filling(w.sets.id, "open")))
	if err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{false, true} {
		if wf, err = w.s.Update(w.as(w.coowner), wf.ID, workflows.Change{Version: wf.Version, Enabled: &on}); err != nil {
			t.Fatal(err)
		}
	}
	if wf.OwnerID != w.coowner || !slices.Equal(w.sets.by, []uuid.UUID{w.owner, w.coowner}) {
		t.Errorf("owner %s, connected by %v", wf.OwnerID, w.sets.by)
	}
}

// A workflow is saved, changed and deleted with what it fills, or not at
// all.
func TestAWorkflowIsNotSavedWithoutItsDataSets(t *testing.T) {
	w := newWorld(t)
	w.sets.id = uuid.NewV7()
	ctx, broken := w.as(w.owner), errors.New("no connection")
	w.sets.broken = broken
	if _, err := w.s.Create(ctx, w.request(filling(w.sets.id, "open"))); !errors.Is(err, broken) {
		t.Errorf("created: %v", err)
	}
	if left, err := w.store.Workflows(ctx, w.channel); err != nil || len(left) != 0 {
		t.Errorf("left %+v %v", left, err)
	}
	w.sets.broken = nil
	wf, err := w.s.Create(ctx, w.request(filling(w.sets.id, "open")))
	if err != nil {
		t.Fatal(err)
	}
	w.sets.broken = broken
	if _, err := w.s.Update(ctx, wf.ID, workflows.Change{Version: 1, Definition: []byte(w.welcome())}); !errors.Is(err, broken) {
		t.Errorf("changed: %v", err)
	}
	if err := w.s.Delete(ctx, wf.ID); !errors.Is(err, broken) {
		t.Errorf("deleted: %v", err)
	}
	if got, err := w.s.Get(ctx, wf.ID); err != nil || got.Version != 1 {
		t.Errorf("after both: %+v %v", got, err)
	}
}

// A draft fills nothing; the workflow it becomes is stored with what it
// fills, or stays a draft.
func TestEnablingADraftConnectsItsDataSets(t *testing.T) {
	w := newWorld(t)
	w.sets.id = uuid.NewV7()
	ctx, broken := w.as(w.owner), errors.New("no connection")
	d := w.propose(t, filling(w.sets.id, "open"))
	if len(w.sets.connected) != 0 {
		t.Errorf("a draft is connected: %v", w.sets.connected)
	}
	w.sets.broken = broken
	if _, err := w.s.Update(ctx, d.ID, workflows.Change{Version: 1, Enabled: new(true)}); !errors.Is(err, broken) {
		t.Errorf("enabled without its data set: %v", err)
	}
	if got, err := w.s.Get(ctx, d.ID); err != nil || got.Enabled || got.Proposal == nil {
		t.Errorf("no draft any more: %+v, %v", got, err)
	}
	w.sets.broken = nil
	got, err := w.s.Update(ctx, d.ID, workflows.Change{Version: 1, Enabled: new(true)})
	if err != nil || !got.Enabled || !slices.Equal(w.sets.connected[d.ID], []uuid.UUID{w.sets.id}) {
		t.Errorf("enabled %+v, %v, connected %v", got, err, w.sets.connected)
	}
}
