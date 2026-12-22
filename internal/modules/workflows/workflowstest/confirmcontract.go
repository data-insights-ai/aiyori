// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// confirmed: a version's confirmation is kept once per person, goes with
// the person's erasure and the workflow's deletion, and a message no
// post step posted names no step.
func confirmed(t *testing.T, s workflows.Store, newWorkflow maker) {
	owner, admin := uuid.NewV7(), uuid.NewV7()
	w := newWorkflow(uuid.NewV7(), owner, "Calls")
	if err := s.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	for _, by := range []uuid.UUID{owner, owner, admin} {
		if err := s.Confirm(t.Context(), workflows.Confirmation{WorkflowID: w.ID, Version: 1, By: by, At: at}); err != nil {
			t.Fatal(err)
		}
	}
	by, err := s.ConfirmedBy(t.Context(), w.ID, 1)
	if err != nil || len(by) != 2 || !slices.Contains(by, owner) || !slices.Contains(by, admin) {
		t.Errorf("version 1 confirmed by %v, %v", by, err)
	}
	by, err = s.ConfirmedBy(t.Context(), w.ID, 2)
	if err != nil || len(by) != 0 {
		t.Errorf("version 2 confirmed by %v, %v", by, err)
	}
	enabled(t, s, w, owner, admin, at)
	unconfirmed(t, s, w, owner, admin, at)
}

// enabled: a version keeps who wrote or enabled it, stored with the save
// alone: a save that fails records nobody. Erasing them takes it.
func enabled(t *testing.T, s workflows.Store, w workflows.Workflow, owner, _ uuid.UUID, at time.Time) {
	got, err := s.EnablerOf(t.Context(), w.ID, 1)
	if err != nil || got != owner {
		t.Errorf("version 1 enabled by %v, %v", got, err)
	}
	writer := uuid.NewV7()
	next := w
	next.Version, next.UpdatedAt = 2, at
	stale := w
	stale.Enabled = !w.Enabled
	err = s.Update(t.Context(), next, stale, true, writer, workflows.Event{WorkflowID: w.ID, Enables: true})
	if !errors.Is(err, workflows.ErrStale) {
		t.Fatalf("a stale save: %v", err)
	}
	_, err = s.EnablerOf(t.Context(), w.ID, 2)
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a failed save recorded an enabler: %v", err)
	}
	if err := s.Update(t.Context(), next, w, true, writer, workflows.Event{WorkflowID: w.ID, Enables: true}); err != nil {
		t.Fatal(err)
	}
	got, err = s.EnablerOf(t.Context(), w.ID, 2)
	if err != nil || got != writer {
		t.Errorf("version 2 enabled by %v, %v", got, err)
	}
	if _, _, err := s.ErasePerson(t.Context(), writer, at, NoHolds); err != nil {
		t.Fatal(err)
	}
	_, err = s.EnablerOf(t.Context(), w.ID, 2)
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("an erased writer still enabled version 2: %v", err)
	}
}

// unconfirmed: erasing a person takes their confirmations, deleting the
// workflow all of them.
func unconfirmed(t *testing.T, s workflows.Store, w workflows.Workflow, owner, admin uuid.UUID, at time.Time) {
	if _, _, err := s.ErasePerson(t.Context(), owner, at, NoHolds); err != nil {
		t.Fatal(err)
	}
	by, err := s.ConfirmedBy(t.Context(), w.ID, 1)
	if err != nil || !slices.Equal(by, []uuid.UUID{admin}) {
		t.Errorf("after the owner's erasure %v, %v", by, err)
	}
	if err := s.Delete(t.Context(), w.ID, NoHolds, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	by, err = s.ConfirmedBy(t.Context(), w.ID, 1)
	if err != nil || len(by) != 0 {
		t.Errorf("after the deletion %v, %v", by, err)
	}
	_, err = s.PostOf(t.Context(), uuid.NewV7())
	if !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a message no step posted: %v", err)
	}
}

// waitsToConfirm: a move keeps the version its calls wait for once per
// person, listed while a run of it is open; the confirmation takes it,
// as do erasing the person and deleting the workflow.
func waitsToConfirm(t *testing.T, s workflows.Store) {
	w := enabledWorkflow(t, s, memberDef)
	r, _, err := s.InsertRun(t.Context(), newRun(w, "member:1", runAt), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	person := uuid.NewV7()
	wait := func(from workflows.Run, at time.Time) workflows.Run {
		t.Helper()
		next := from
		next.State, next.WaitUntil, next.UpdatedAt = workflows.RunWaiting, r.Deadline, at
		ev := workflows.RunEventOf(next)
		ev.Unconfirmed = workflows.UnconfirmedOf(w, person, w.Version, at)
		if err := s.MoveRun(t.Context(), next, from, nil, ev); err != nil {
			t.Fatal(err)
		}
		return next
	}
	wait(wait(r, runAt.Add(time.Second)), runAt.Add(2*time.Second))
	list, err := s.UnconfirmedOf(t.Context(), person, uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(list) != 1 || list[0].WorkflowID != w.ID || list[0].Version != w.Version || list[0].ChannelID != w.ChannelID ||
		!list[0].CreatedAt.Equal(runAt.Add(time.Second)) {
		t.Fatalf("waits %+v, %v", list, err)
	}
	if got, err := s.UnconfirmedOne(t.Context(), person, list[0].ID); err != nil || got.ID != list[0].ID {
		t.Errorf("one %+v, %v", got, err)
	}
	if others, err := s.UnconfirmedOf(t.Context(), uuid.NewV7(), uuid.UUID{}, time.Time{}, uuid.UUID{}, 10); err != nil || len(others) != 0 {
		t.Errorf("another's %+v, %v", others, err)
	}
	if other, err := s.UnconfirmedOf(t.Context(), person, uuid.NewV7(), time.Time{}, uuid.UUID{}, 10); err != nil || len(other) != 0 {
		t.Errorf("in another channel %+v, %v", other, err)
	}
	confirmedThenErased(t, s, w, r, person, list[0].ID, wait)
}

// confirmedThenErased: the confirmation takes the wait, so do erasing the
// person and the end of the run.
func confirmedThenErased(
	t *testing.T, s workflows.Store, w workflows.Workflow, r workflows.Run, person, id uuid.UUID,
	wait func(workflows.Run, time.Time) workflows.Run,
) {
	if err := s.Confirm(t.Context(), workflows.Confirmation{WorkflowID: w.ID, Version: w.Version, By: person, At: runAt.Add(3 * time.Second)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UnconfirmedOne(t.Context(), person, id); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("after the confirmation: %v", err)
	}
	woken, err := s.Run(t.Context(), r.ID)
	if err != nil {
		t.Fatal(err)
	}
	waiting := wait(woken, runAt.Add(time.Minute))
	if _, _, err := s.ErasePerson(t.Context(), person, runAt.Add(time.Minute), NoHolds); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UnconfirmedOne(t.Context(), person, id); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("after the erasure: %v", err)
	}
	again := wait(waiting, runAt.Add(2*time.Minute))
	if _, err := s.UnconfirmedOne(t.Context(), person, id); err != nil {
		t.Errorf("waiting again: %v", err)
	}
	ended := again
	ended.State, ended.EndedAt, ended.UpdatedAt = workflows.RunFailed, runAt.Add(3*time.Minute), runAt.Add(3*time.Minute)
	if err := s.MoveRun(t.Context(), ended, again, nil, workflows.RunEventOf(ended)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UnconfirmedOne(t.Context(), person, id); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("with its run ended: %v", err)
	}
}

// superseded: a new version ends what an older one waited for: its
// request goes, and its waiting run is woken with a job, to end.
func superseded(t *testing.T, s workflows.Store, enqueued func() []uuid.UUID) {
	w := enabledWorkflow(t, s, memberDef)
	r, _, err := s.InsertRun(t.Context(), newRun(w, "member:1", runAt), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	person := uuid.NewV7()
	waiting := r
	waiting.State, waiting.WaitUntil, waiting.UpdatedAt = workflows.RunWaiting, r.Deadline, runAt.Add(time.Second)
	ev := workflows.RunEventOf(waiting)
	ev.Unconfirmed = workflows.UnconfirmedOf(w, person, w.Version, runAt)
	if err := s.MoveRun(t.Context(), waiting, r, nil, ev); err != nil {
		t.Fatal(err)
	}
	enqueued()
	next := w
	next.Version, next.UpdatedAt = w.Version+1, runAt.Add(time.Minute)
	if err := s.Update(t.Context(), next, w, true, w.OwnerID, workflows.Event{WorkflowID: w.ID}); err != nil {
		t.Fatal(err)
	}
	list, err := s.UnconfirmedOf(t.Context(), person, uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(list) != 0 {
		t.Errorf("still waits %+v, %v", list, err)
	}
	woken, err := s.Run(t.Context(), r.ID)
	if err != nil || woken.State != workflows.RunRunning || !slices.Contains(enqueued(), r.ID) {
		t.Errorf("the run is %s, %v; want it woken with a job", woken.State, err)
	}
}

// confirmedAsAsked: a confirmation holds for the current version alone,
// and one that names none only while its person was asked about it and
// about no earlier one.
func confirmedAsAsked(t *testing.T, s workflows.Store) {
	first := enabledWorkflow(t, s, memberDef)
	person := uuid.NewV7()
	yes := workflows.Confirmation{WorkflowID: first.ID, Version: first.Version, By: person, At: runAt, Asked: true}
	refused := func(c workflows.Confirmation, want error, when string) {
		t.Helper()
		if err := s.Confirm(t.Context(), c); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", when, err, want)
		}
	}
	refused(yes, workflows.ErrUnseen, "never asked")
	askedOf(t, s, first, person)
	second := first
	second.Version, second.UpdatedAt = first.Version+1, runAt.Add(time.Minute)
	if err := s.Update(t.Context(), second, first, true, first.OwnerID, workflows.Event{WorkflowID: first.ID}); err != nil {
		t.Fatal(err)
	}
	refused(yes, workflows.ErrStale, "the version before")
	yes.Version = second.Version
	refused(yes, workflows.ErrUnseen, "asked about the version before")
	askedOf(t, s, second, person)
	refused(yes, workflows.ErrUnseen, "asked about both")
	yes.Asked = false
	refused(yes, nil, "named")
	yes.Asked = true
	refused(yes, nil, "confirmed already")
	yes.WorkflowID = uuid.NewV7()
	refused(yes, workflows.ErrNotFound, "no such workflow")
}

// askedOf has a run of w wait for person to confirm its version.
func askedOf(t *testing.T, s workflows.Store, w workflows.Workflow, person uuid.UUID) {
	t.Helper()
	r, _, err := s.InsertRun(t.Context(), newRun(w, "member:"+uuid.NewV7().String(), runAt), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	waiting := r
	waiting.State, waiting.WaitUntil, waiting.UpdatedAt = workflows.RunWaiting, r.Deadline, runAt.Add(time.Second)
	ev := workflows.RunEventOf(waiting)
	ev.Unconfirmed = workflows.UnconfirmedOf(w, person, w.Version, runAt)
	if err := s.MoveRun(t.Context(), waiting, r, nil, ev); err != nil {
		t.Fatal(err)
	}
}

// reviewed: a person's own copy paused for review waits for that person
// alone, oldest first, until it is deleted.
func reviewed(t *testing.T, s workflows.Store, newWorkflow maker) {
	person, other := uuid.NewV7(), uuid.NewV7()
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	ids := copiedForReview(t, s, newWorkflow, person, at)
	got, err := s.Reviewing(t.Context(), person, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(got) != 2 || got[0].WorkflowID != ids[0] || got[0].Name != "Report" || !got[0].CreatedAt.Equal(at) {
		t.Fatalf("what waits for the person: %+v, %v", got, err)
	}
	if page, err := s.Reviewing(t.Context(), person, got[0].CreatedAt, got[0].WorkflowID, 10); err != nil || len(page) != 1 || page[0].WorkflowID != ids[1] {
		t.Errorf("the next page: %+v, %v", page, err)
	}
	if theirs, err := s.Reviewing(t.Context(), other, time.Time{}, uuid.UUID{}, 10); err != nil || len(theirs) != 0 {
		t.Errorf("another person's: %+v, %v", theirs, err)
	}
	if _, err := s.ReviewingOne(t.Context(), other, ids[0]); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("another person's one: %v", err)
	}
	deletedReview(t, s, person, ids)
}

// deletedReview: the first of ids deleted waits no more, the second does.
func deletedReview(t *testing.T, s workflows.Store, person uuid.UUID, ids []uuid.UUID) {
	t.Helper()
	if err := s.Delete(t.Context(), ids[0], NoHolds, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReviewingOne(t.Context(), person, ids[0]); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("deleted, it still waits: %v", err)
	}
	if one, err := s.ReviewingOne(t.Context(), person, ids[1]); err != nil || one.Name != "Digest" {
		t.Errorf("the other: %+v, %v", one, err)
	}
}

// copiedForReview copies two of person's own workflows paused for review,
// a minute apart from at, and returns their ids.
func copiedForReview(t *testing.T, s workflows.Store, newWorkflow maker, person uuid.UUID, at time.Time) []uuid.UUID {
	t.Helper()
	var ids []uuid.UUID
	for i, name := range []string{"Report", "Digest"} {
		w := newWorkflow(uuid.UUID{}, person, name)
		w.Scope, w.ChannelID, w.Enabled, w.PausedReason = workflows.ScopePerson, uuid.UUID{}, false, workflows.ErrorReview
		w.CreatedAt = at.Add(time.Duration(i) * time.Minute)
		if _, err := s.InsertCopy(t.Context(), workflows.Copy{Workflow: w}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, w.ID)
	}
	return ids
}

// copyLimited: a copy keeps its source's limits through a change that
// writes no version, and loses them with the first version written.
func copyLimited(t *testing.T, s workflows.Store, newWorkflow maker) {
	owner := uuid.NewV7()
	w := newWorkflow(uuid.NewV7(), owner, "Copied")
	if _, err := s.InsertCopy(t.Context(), workflows.Copy{Workflow: w}); err != nil {
		t.Fatal(err)
	}
	read, err := s.Workflow(t.Context(), w.ID)
	if err != nil || !read.CopyLimits {
		t.Fatalf("the copy: %+v %v; want its source's limits", read, err)
	}
	renamed := read
	renamed.Name = "Renamed"
	if err := s.Update(t.Context(), renamed, read, false, owner, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	if read, err = s.Workflow(t.Context(), w.ID); err != nil || !read.CopyLimits {
		t.Fatalf("renamed: %+v %v; want its source's limits still", read, err)
	}
	edited := read
	edited.Version++
	if err := s.Update(t.Context(), edited, read, true, owner, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Workflow(t.Context(), w.ID); err != nil || got.CopyLimits {
		t.Errorf("a version written: %+v %v; want the policy's limits", got, err)
	}
}

// buried: a deleted copy stays deleted (CopyOf, CopyIDs) and is copied
// never again, until EndCopy; a workflow that is no copy leaves nothing.
func buried(t *testing.T, s workflows.Store, newWorkflow maker) {
	copied, plain := newWorkflow(uuid.NewV7(), uuid.NewV7(), "Copied"), newWorkflow(uuid.NewV7(), uuid.NewV7(), "Plain")
	if _, err := s.InsertCopy(t.Context(), workflows.Copy{Workflow: copied}); err != nil {
		t.Fatal(err)
	}
	if err := s.Insert(t.Context(), plain, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	for _, w := range []workflows.Workflow{copied, plain} {
		if err := s.Delete(t.Context(), w.ID, NoHolds, workflows.Event{}); err != nil {
			t.Fatal(err)
		}
	}
	added, err := s.InsertCopy(t.Context(), workflows.Copy{Workflow: copied})
	if err != nil || added {
		t.Errorf("a deleted copy copied again: %v %v", added, err)
	}
	st, err := s.CopyOf(t.Context(), copied.ID)
	if err != nil || st.Found || !st.Deleted {
		t.Errorf("the deleted copy: %+v %v", st, err)
	}
	st, err = s.CopyOf(t.Context(), plain.ID)
	if err != nil || st.Found || st.Deleted {
		t.Errorf("a deleted workflow that is no copy: %+v %v", st, err)
	}
	ended(t, s, copied.ID)
}

// ended: the deleted copy id is listed until EndCopy.
func ended(t *testing.T, s workflows.Store, id uuid.UUID) {
	t.Helper()
	ids, err := s.CopyIDs(t.Context(), uuid.UUID{}, 10)
	if err != nil || !slices.Equal(ids, []uuid.UUID{id}) {
		t.Errorf("copies %v %v", ids, err)
	}
	if err := s.EndCopy(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	ids, err = s.CopyIDs(t.Context(), uuid.UUID{}, 10)
	if err != nil || len(ids) != 0 {
		t.Errorf("copies once ended %v %v", ids, err)
	}
}

// dropped: a held copy whose source went is deleted, deleted as a copy;
// one that ran stays, held again or not, as its runs may be held.
func dropped(t *testing.T, s workflows.Store, newWorkflow maker) {
	held, enabled := newWorkflow(uuid.NewV7(), uuid.NewV7(), "Held"), newWorkflow(uuid.NewV7(), uuid.NewV7(), "Ran")
	for _, w := range []workflows.Workflow{held, enabled} {
		w.Enabled, w.PausedReason = false, workflows.ErrorSourcePaused
		if _, err := s.InsertCopy(t.Context(), workflows.Copy{Workflow: w}); err != nil {
			t.Fatal(err)
		}
	}
	read, err := s.Workflow(t.Context(), enabled.ID)
	if err != nil || !workflows.Held(read) {
		t.Fatalf("held: %+v %v", read, err)
	}
	on := read
	on.Enabled, on.PausedReason = true, ""
	if err := s.Update(t.Context(), on, read, false, read.OwnerID, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	lost := on
	lost.Enabled, lost.PausedReason = false, workflows.ErrorOwnerLost
	if err := s.Update(t.Context(), lost, on, false, read.OwnerID, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	for _, w := range []workflows.Workflow{held, enabled} {
		if _, err := s.DropHeldCopy(t.Context(), w.ID, workflows.Event{WorkflowID: w.ID, ChannelID: w.ChannelID}); err != nil {
			t.Fatal(err)
		}
	}
	st, err := s.CopyOf(t.Context(), held.ID)
	if err != nil || st.Found || !st.Deleted {
		t.Errorf("the held copy: %+v %v", st, err)
	}
	st, err = s.CopyOf(t.Context(), enabled.ID)
	if err != nil || !st.Found {
		t.Errorf("the copy that ran: %+v %v", st, err)
	}
}
