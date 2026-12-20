// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// holding are the holds of a test: whatever scope it points to now.
func holding(scope *records.HeldScope) workflows.Holds {
	return func(context.Context) (records.HeldScope, error) { return *scope, nil }
}

// ownWorkflow stores an enabled workflow of the person's own whose step
// posts in place.
func ownWorkflow(t *testing.T, s workflows.Store, person, place uuid.UUID, name string) workflows.Workflow {
	t.Helper()
	w := workflows.Workflow{
		ID: uuid.NewV7(), Scope: workflows.ScopePerson, OwnerID: person, Name: name, Enabled: true, Version: 1,
		Definition: []byte(`{"trigger":{"kind":"member","place":"` + place.String() + `"},"steps":[{"id":"a","kind":"post","place":"` +
			place.String() + `","text":"x"}]}`),
		CreatedAt: runAt.Add(-time.Hour), UpdatedAt: runAt.Add(-time.Hour),
	}
	if err := s.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	return w
}

// gone reports whether the run is no more.
func gone(t *testing.T, s workflows.Store, id uuid.UUID) bool {
	t.Helper()
	_, err := s.Run(t.Context(), id)
	return errors.Is(err, workflows.ErrNotFound)
}

// deletedUnderHold: deleting a workflow while a hold keeps one of its
// runs deletes the others and the workflow for every reader, frees its
// name and keeps the held run, until the purge after the hold.
func deletedUnderHold(t *testing.T, s workflows.Store) {
	custodian := uuid.NewV7()
	scope := records.HeldScope{Custodians: []uuid.UUID{custodian}}
	w := enabledWorkflow(t, s, memberDef)
	kept := endedRun(t, s, w, "member:1", runAt, map[string]string{"trigger.text": "held"}, custodian)
	free := endedRun(t, s, w, "member:2", runAt, map[string]string{"trigger.text": "free"}, uuid.UUID{})
	err := s.Delete(t.Context(), w.ID, nil, workflows.Event{})
	if !errors.Is(err, workflows.ErrNoHolds) || gone(t, s, kept.ID) {
		t.Fatalf("a delete without the holds: %v", err)
	}
	if err := s.Delete(t.Context(), w.ID, holding(&scope), workflows.Event{ChannelID: w.ChannelID, WorkflowID: w.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Workflow(t.Context(), w.ID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("the deleted workflow: %v", err)
	}
	if gone(t, s, kept.ID) || !gone(t, s, free.ID) {
		t.Error("want the held run kept and the other gone")
	}
	again := w
	again.ID = uuid.NewV7()
	if err := s.Insert(t.Context(), again, 50, workflows.Event{}); err != nil {
		t.Errorf("the name of the deleted workflow: %v", err)
	}
	purge(t, s, scope)
	if gone(t, s, kept.ID) {
		t.Error("purged while held")
	}
	purge(t, s, records.HeldScope{})
	if !gone(t, s, kept.ID) {
		t.Error("kept after the hold")
	}
}

// purge pages through the deleted workflows two at a time, as the
// retention sweep does, and returns how many went.
func purge(t *testing.T, s workflows.Store, scope records.HeldScope) int {
	t.Helper()
	total := 0
	for after := (uuid.UUID{}); ; {
		n, next, err := s.PurgeDeleted(t.Context(), holding(&scope), after, 2)
		if err != nil {
			t.Fatal(err)
		}
		total += n
		if next == (uuid.UUID{}) {
			return total
		}
		after = next
	}
}

// purgedBehindHeld: more deleted workflows than one page that a hold
// keeps never stop the purge of one behind them that none keeps.
func purgedBehindHeld(t *testing.T, s workflows.Store) {
	held, freed := uuid.NewV7(), uuid.NewV7()
	scope := records.HeldScope{Custodians: []uuid.UUID{held, freed}}
	var kept []workflows.Run
	for i := range 3 {
		w := enabledWorkflow(t, s, memberDef)
		kept = append(kept, endedRun(t, s, w, fmt.Sprint("member:", i), runAt, nil, held))
		if err := s.Delete(t.Context(), w.ID, holding(&scope), workflows.Event{}); err != nil {
			t.Fatal(err)
		}
	}
	last := enabledWorkflow(t, s, memberDef)
	behind := endedRun(t, s, last, "member:9", runAt, nil, freed)
	if err := s.Delete(t.Context(), last.ID, holding(&scope), workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	scope.Custodians = []uuid.UUID{held}
	if n := purge(t, s, scope); n < 1 || !gone(t, s, behind.ID) {
		t.Errorf("purged %d, the one behind the held ones not", n)
	}
	for _, r := range kept {
		if gone(t, s, r.ID) {
			t.Errorf("a held run went: %v", r.ID)
		}
	}
}

// erasedUnderHold: erasing a person deletes their own workflows, but the
// runs a hold keeps stay, the one that acted in a held channel too, and
// a held run of a channel's workflow keeps naming them.
func erasedUnderHold(t *testing.T, s workflows.Store) {
	ann, held, free := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	scope := records.HeldScope{Channels: []uuid.UUID{held}}
	mine := func(r *workflows.Run) { r.PersonID = ann }
	there := ownWorkflow(t, s, ann, held, "There")
	elsewhere := ownWorkflow(t, s, ann, free, "Elsewhere")
	acted := endedRunOf(t, s, there, "member:1", runAt, map[string]string{"trigger.text": "x"}, mine)
	notHeld := endedRunOf(t, s, elsewhere, "member:2", runAt, map[string]string{"trigger.text": "y"}, mine)
	channels := enabledWorkflow(t, s, memberDef)
	scope.Channels = append(scope.Channels, channels.ChannelID)
	started := endedRun(t, s, channels, "member:3", runAt, map[string]string{"trigger.person": ann.String()}, ann)
	_, deleted, err := s.ErasePerson(t.Context(), ann, runAt.Add(time.Hour), holding(&scope))
	if err != nil || len(deleted) != 2 {
		t.Fatalf("erased: %+v %v", deleted, err)
	}
	if own, err := s.PersonWorkflows(t.Context(), ann); err != nil || len(own) != 0 {
		t.Errorf("her own after the erasure: %+v %v", own, err)
	}
	if gone(t, s, acted.ID) || !gone(t, s, notHeld.ID) {
		t.Error("want the run that acted in the held channel kept and the other gone")
	}
	if r, err := s.Run(t.Context(), started.ID); err != nil || r.StartedBy != ann || r.Data["trigger.person"] != ann.String() {
		t.Errorf("a held run of a channel's workflow: %+v %v", r, err)
	}
}

// personArmed: a person's own workflow is armed for its trigger kind
// everywhere, as a channel's with an owner is.
func personArmed(t *testing.T, s workflows.Store) {
	own := ownWorkflow(t, s, uuid.NewV7(), uuid.NewV7(), "Mine")
	armed, err := s.TriggeredEverywhere(t.Context(), "member", uuid.UUID{}, 100)
	if err != nil || !slices.ContainsFunc(armed, func(a workflows.Armed) bool { return a.ID == own.ID && a.OwnerID == own.OwnerID }) {
		t.Errorf("armed: %+v %v", armed, err)
	}
}

// personNotBusiest: a person's own workflow's runs, which have no
// channel and no admin sees, are not among the busiest workflows.
func personNotBusiest(t *testing.T, s workflows.Store) {
	ann := uuid.NewV7()
	own := ownWorkflow(t, s, ann, uuid.NewV7(), "Busy")
	endedRunOf(t, s, own, "member:1", runAt, map[string]string{"trigger.text": "x"}, func(r *workflows.Run) { r.PersonID = ann })
	busiest, err := s.BusiestWorkflows(t.Context(), runAt.Add(-time.Hour), 1000)
	if err != nil || slices.ContainsFunc(busiest, func(u workflows.RunUse) bool { return u.WorkflowID == own.ID }) {
		t.Errorf("busiest: %+v %v", busiest, err)
	}
}

// openHeldRunsEnd: a workflow deleted while a hold keeps an open run
// ends that run as canceled, so it neither waits for ever nor fills the
// overdue runs, and its waiting step is found with the workflow's owner,
// for the round to close what it asked.
func openHeldRunsEnd(t *testing.T, s workflows.Store) {
	w := enabledWorkflow(t, s, memberDef)
	scope := records.HeldScope{Channels: []uuid.UUID{w.ChannelID}}
	open, st := asking(t, s, w, "member:1")
	if err := s.Delete(t.Context(), w.ID, holding(&scope), workflows.Event{ChannelID: w.ChannelID, WorkflowID: w.ID}); err != nil {
		t.Fatal(err)
	}
	r, err := s.Run(t.Context(), open.ID)
	if err != nil || r.State != workflows.RunCanceled || r.EndedAt.IsZero() {
		t.Fatalf("the held open run: %+v %v", r, err)
	}
	overdue, err := s.OverdueRuns(t.Context(), open.Deadline.Add(time.Hour), 1000)
	if err != nil || slices.ContainsFunc(overdue, func(o workflows.Run) bool { return o.ID == open.ID }) {
		t.Errorf("overdue: %v", err)
	}
	found, err := s.AbandonedSteps(t.Context(), "agent", uuid.UUID{}, 1000)
	at := slices.IndexFunc(found, func(a workflows.Abandoned) bool { return a.RunID == open.ID })
	if err != nil || at < 0 || found[at].Step.EffectID != st.EffectID || found[at].Workflow.OwnerID != w.OwnerID ||
		found[at].Workflow.Scope != w.Scope {
		t.Errorf("its waiting step: %+v %v", found, err)
	}
	abandonedOf(t, s, w.ID, open.ID)
}

// abandonedOf checks that the workflow's abandoned steps are its run's
// alone, and that another workflow's are not them.
func abandonedOf(t *testing.T, s workflows.Store, workflowID, runID uuid.UUID) {
	t.Helper()
	mine, err := s.AbandonedSteps(t.Context(), "agent", workflowID, 1000)
	if err != nil || len(mine) != 1 || mine[0].RunID != runID {
		t.Errorf("of the workflow: %+v %v", mine, err)
	}
	other, err := s.AbandonedSteps(t.Context(), "agent", uuid.NewV7(), 1000)
	if err != nil || len(other) != 0 {
		t.Errorf("of another workflow: %+v %v", other, err)
	}
}
