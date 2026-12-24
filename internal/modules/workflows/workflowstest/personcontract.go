// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// personal checks a person's own workflows (scope person): listed for
// their person alone, never in the admins' overview, named and counted
// per person, changed from the owner read, and deleted with their runs
// when the person is erased, while a channel's workflow they own pauses.
func personal(t *testing.T, s workflows.Store, newWorkflow maker) {
	ann, bob := uuid.NewV7(), uuid.NewV7()
	own := func(owner uuid.UUID, name string) workflows.Workflow {
		w := newWorkflow(uuid.UUID{}, owner, name)
		w.Scope = workflows.ScopePerson
		return w
	}
	mine := own(ann, "Digest")
	personalNames(t, s, own, mine, bob)
	personalRead(t, s, mine)
	channels := newWorkflow(uuid.NewV7(), ann, "Triage")
	if err := s.Insert(t.Context(), channels, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	run := personalRun(t, s, mine)
	paused, deleted, err := s.ErasePerson(t.Context(), ann, mine.CreatedAt.AddDate(0, 0, 1), NoHolds)
	if err != nil || len(deleted) != 2 || len(paused) != 1 || paused[0].ID != channels.ID {
		t.Fatalf("erased: paused %+v, deleted %+v, %v", paused, deleted, err)
	}
	if _, err := s.Workflow(t.Context(), mine.ID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("Ann's own after her erasure: %v", err)
	}
	if _, err := s.Run(t.Context(), run); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("its run after her erasure: %v", err)
	}
	if left, err := s.PersonWorkflows(t.Context(), bob); err != nil || len(left) != 1 {
		t.Errorf("Bob's own stay: %+v %v", left, err)
	}
}

// personalNames stores Ann's own two, Bob's of the same name, and
// refuses Ann's second name and her third past the limit of 2.
func personalNames(t *testing.T, s workflows.Store, own func(uuid.UUID, string) workflows.Workflow, mine workflows.Workflow, bob uuid.UUID) {
	ann := mine.OwnerID
	if err := s.Insert(t.Context(), mine, 2, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	err := s.Insert(t.Context(), own(ann, "Digest"), 2, workflows.Event{})
	if !errors.Is(err, workflows.ErrNameTaken) {
		t.Errorf("a name the person has: %v", err)
	}
	if err := s.Insert(t.Context(), own(bob, "Digest"), 2, workflows.Event{}); err != nil {
		t.Errorf("the name of another person's: %v", err)
	}
	if err := s.Insert(t.Context(), own(ann, "Second"), 2, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	err = s.Insert(t.Context(), own(ann, "Third"), 2, workflows.Event{})
	if !errors.Is(err, workflows.ErrConflict) || errors.Is(err, workflows.ErrNameTaken) {
		t.Errorf("past the limit per person: %v", err)
	}
}

// personalRead reads Ann's own back, changes it, and finds it in her
// list and not in the admins' overview.
func personalRead(t *testing.T, s workflows.Store, mine workflows.Workflow) {
	ann := mine.OwnerID
	got, err := s.Workflow(t.Context(), mine.ID)
	if err != nil || !got.Personal() || got.OwnerID != ann || got.ChannelID != (uuid.UUID{}) {
		t.Fatalf("read back: %+v %v", got, err)
	}
	renamed := got
	renamed.Name, renamed.Enabled = "Morning digest", false
	if err := s.Update(t.Context(), renamed, got, false, ann, workflows.Event{}); err != nil {
		t.Errorf("a change from the state read: %v", err)
	}
	list, err := s.PersonWorkflows(t.Context(), ann)
	if err != nil || len(list) != 2 || list[0].ID != mine.ID || list[0].Name != "Morning digest" || list[0].OwnerID != ann {
		t.Errorf("Ann's own: %+v %v", list, err)
	}
	all, err := s.All(t.Context(), uuid.UUID{}, 10)
	if err != nil || len(all) != 0 {
		t.Errorf("the admins' overview: %+v %v", all, err)
	}
}

// personalRun stores a run of Ann's own, which belongs to her: in what
// she owns and the runs that name her, for her export.
func personalRun(t *testing.T, s workflows.Store, mine workflows.Workflow) uuid.UUID {
	ann := mine.OwnerID
	owned, err := s.OwnedBy(t.Context(), ann)
	if err != nil || len(owned) != 3 {
		t.Errorf("what Ann owns, for her export: %+v %v", owned, err)
	}
	r := workflows.Run{
		ID: uuid.NewV7(), WorkflowID: mine.ID, Version: 1, PersonID: ann, Trigger: "command", TriggerKey: "command:1",
		Data: map[string]string{}, Position: "/steps/0", Deadline: mine.CreatedAt.AddDate(0, 0, 30),
		CreatedAt: mine.CreatedAt, UpdatedAt: mine.CreatedAt,
	}
	stored, _, err := s.InsertRun(t.Context(), r, workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil || stored.PersonID != ann || stored.ChannelID != (uuid.UUID{}) {
		t.Fatalf("a run of Ann's own: %+v %v", stored, err)
	}
	if of, err := s.RunsOf(t.Context(), ann); err != nil || len(of) != 1 || of[0].ID != r.ID {
		t.Errorf("the runs of Ann's own, for her export: %+v %v", of, err)
	}
	personalRetry(t, s, stored)
	return r.ID
}

// personalRetry: a failed run of Ann's own, turned on again, goes on, as
// she owns it though her row keeps her apart from owner_id.
func personalRetry(t *testing.T, s workflows.Store, r workflows.Run) {
	read, err := s.Workflow(t.Context(), r.WorkflowID)
	if err != nil {
		t.Fatal(err)
	}
	on := read
	on.Enabled = true
	if err := s.Update(t.Context(), on, read, false, read.OwnerID, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	failed := r
	failed.Data = map[string]string{"trigger.text": "again"}
	failed.State, failed.Error, failed.EndedAt, failed.UpdatedAt = workflows.RunFailed, workflows.ErrorStepFailed, r.CreatedAt, r.CreatedAt.Add(time.Second)
	if err := s.MoveRun(t.Context(), failed, r, nil, workflows.RunEventOf(failed)); err != nil {
		t.Fatal(err)
	}
	next := failed
	next.Error, next.EndedAt, next.UpdatedAt = "", time.Time{}, r.CreatedAt.Add(time.Minute)
	got, err := s.RetryRun(t.Context(), next, failed, workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil || got.State == workflows.RunFailed {
		t.Errorf("a retry of Ann's own: %+v %v", got, err)
	}
}

func storedAccounts(t *testing.T, s workflows.Store) {
	w := enabledWorkflow(t, s, memberDef)
	account := uuid.NewV7()
	if _, err := s.SetAccount(t.Context(), w.ID, account); err != nil {
		t.Fatal(err)
	}
	has := func(workflowID, accountID uuid.UUID, want bool, what string) {
		t.Helper()
		got, err := s.HasAccount(t.Context(), workflowID, accountID)
		if err != nil || got != want {
			t.Errorf("%s: %v %v; want %v", what, got, err, want)
		}
	}
	has(w.ID, account, true, "the workflow's account")
	has(w.ID, uuid.NewV7(), false, "another account")
	has(uuid.NewV7(), account, false, "another workflow")
	if err := s.Delete(t.Context(), w.ID, NoHolds, workflows.Event{ChannelID: w.ChannelID, WorkflowID: w.ID}); err != nil {
		t.Fatal(err)
	}
	has(w.ID, account, false, "a deleted workflow")
}
