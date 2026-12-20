// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"context"
	"errors"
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
	if n, err := s.PurgeDeleted(t.Context(), holding(&scope), 10); err != nil || n != 0 || gone(t, s, kept.ID) {
		t.Errorf("purged %d while held: %v", n, err)
	}
	scope = records.HeldScope{}
	if n, err := s.PurgeDeleted(t.Context(), holding(&scope), 10); err != nil || n != 1 || !gone(t, s, kept.ID) {
		t.Errorf("purged %d after the hold: %v", n, err)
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
