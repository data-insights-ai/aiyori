// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

// The parts of RunStoreContract about a run's life beyond its steps: the
// people it names, the places its account joined, a new owner, the runs
// the round ends or requeues, a retry.

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// withData is data with the names and values of pairs.
func withData(data map[string]string, pairs ...string) map[string]string {
	for i := 0; i < len(pairs); i += 2 {
		data[pairs[i]] = pairs[i+1]
	}
	return data
}

func people(t *testing.T, s workflows.Store) {
	w := enabledWorkflow(t, s, memberDef)
	person, other := uuid.NewV7(), uuid.NewV7()
	l := workflows.RunLimits{PerHour: 10, AtOnce: 10}
	add := func(key string, startedBy uuid.UUID, data map[string]string) workflows.Run {
		r := newRun(w, key, runAt)
		r.StartedBy, r.Data = startedBy, data
		got, _, err := s.InsertRun(t.Context(), r, l)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	asked := add("command:1", person, map[string]string{"trigger.person": person.String(), "trigger.text": "hi", "trigger.place": "c"})
	wrote := add("message:1", uuid.UUID{}, map[string]string{"trigger.author": person.String(), "trigger.message": "m"})
	joined := add("member:1", uuid.UUID{}, map[string]string{"trigger.member": person.String()})
	owned := add("entry:1", uuid.UUID{}, map[string]string{"trigger.owner": person.String()})
	answered := map[string]string{"trigger.person": other.String(), "trigger.text": "theirs", "steps.ask.answeredBy": person.String()}
	workflows.Names(answered, person.String())
	poll := map[string]string{
		"trigger.author": person.String(), "trigger.options": "Ann, Bob", "trigger.counts": "Ann 2, Bob 1", "trigger.winner": "Ann", "trigger.voters": "3",
	}
	polled := add("poll:1", uuid.UUID{}, poll)
	form := add("form:1", uuid.UUID{}, map[string]string{"trigger.person": person.String(), "trigger.values.why": "ill", "trigger.action": "Send"})
	fromPoll := add("start:2", uuid.UUID{}, withData(polled.HandOn("Ann won", true), "trigger.text", "Ann won"))
	involved := add("command:2", uuid.UUID{}, answered)
	handed := add("start:1", uuid.UUID{}, withData(asked.HandOn("hi", true), "trigger.person", other.String(), "trigger.text", "hi"))
	add("member:2", uuid.UUID{}, map[string]string{"trigger.member": other.String()})
	named, err := s.RunsOf(t.Context(), person)
	if err != nil || !slices.Equal(ids(named), []uuid.UUID{asked.ID, wrote.ID, joined.ID, owned.ID, polled.ID, form.ID, fromPoll.ID, involved.ID, handed.ID}) {
		t.Fatalf("the runs naming the person: %v %v", ids(named), err)
	}
	if _, _, err := s.ErasePerson(t.Context(), person, runAt.Add(time.Minute), NoHolds); err != nil {
		t.Fatal(err)
	}
	if named, err := s.RunsOf(t.Context(), person); err != nil || len(named) != 0 {
		t.Errorf("after the erasure: %v %v", ids(named), err)
	}
	got, err := s.Run(t.Context(), asked.ID)
	if err != nil || got.StartedBy != (uuid.UUID{}) || !maps.Equal(got.Data, map[string]string{"trigger.place": "c"}) {
		t.Errorf("the run the person started: %+v %v", got, err)
	}
	// Nor does anything a poll's author or who answered a form wrote.
	for _, c := range []struct {
		id   uuid.UUID
		left map[string]string
	}{{polled.ID, map[string]string{"trigger.voters": "3"}}, {form.ID, map[string]string{"trigger.action": "Send"}}, {fromPoll.ID, map[string]string{}}} {
		r, err := s.Run(t.Context(), c.id)
		if err != nil || !maps.Equal(r.Data, c.left) {
			t.Errorf("a run they wrote in: %+v %v, want %v", r.Data, err, c.left)
		}
	}
	// What another person wrote stays, and who is not the erased one.
	got, err = s.Run(t.Context(), involved.ID)
	if err != nil || !maps.Equal(got.Data, map[string]string{"trigger.person": other.String(), "trigger.text": "theirs"}) {
		t.Errorf("the run the person answered in: %+v %v", got, err)
	}
	got, err = s.Run(t.Context(), handed.ID)
	if err != nil || !maps.Equal(got.Data, map[string]string{"trigger.person": other.String()}) {
		t.Errorf("the run that was handed their words: %+v %v", got, err)
	}
	if others, err := s.RunsOf(t.Context(), other); err != nil || len(others) != 3 {
		t.Errorf("another person's run: %v %v", ids(others), err)
	}
	// A job that read the run before the erasure writes nothing back.
	next := asked
	next.Position = "/steps/1"
	if err := s.MoveRun(t.Context(), next, asked, nil, workflows.RunEventOf(next)); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("a move read before the erasure: %v", err)
	}
}

func ids(rs []workflows.Run) []uuid.UUID {
	out := make([]uuid.UUID, len(rs))
	for i, r := range rs {
		out[i] = r.ID
	}
	return out
}

func places(t *testing.T, s workflows.Store) {
	w := enabledWorkflow(t, s, memberDef)
	account, place := uuid.NewV7(), uuid.NewV7()
	if err := s.JoinPlace(t.Context(), w.ID, account, place); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a place of an account the workflow does not have: %v", err)
	}
	if _, err := s.SetAccount(t.Context(), w.ID, account); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.JoinPlace(t.Context(), w.ID, account, place); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.AccountPlaces(t.Context(), account); err != nil || !slices.Equal(got, []uuid.UUID{place}) {
		t.Errorf("places: %v %v", got, err)
	}
	if err := s.Delete(t.Context(), w.ID, NoHolds, workflows.Event{ChannelID: w.ChannelID, WorkflowID: w.ID}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.AccountPlaces(t.Context(), account); err != nil || len(got) != 1 {
		t.Errorf("the places outlive the workflow, for the account's retirement: %v %v", got, err)
	}
	if err := s.JoinPlace(t.Context(), w.ID, account, uuid.NewV7()); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("a place after the delete: %v", err)
	}
	if err := s.LeavePlace(t.Context(), account, place); err != nil {
		t.Fatal(err)
	}
	if got, err := s.AccountPlaces(t.Context(), account); err != nil || len(got) != 0 {
		t.Errorf("after leaving: %v %v", got, err)
	}
}

func newOwner(t *testing.T, s workflows.Store, enqueued func() []uuid.UUID) {
	w := enabledWorkflow(t, s, memberDef)
	l := workflows.RunLimits{PerHour: 10, AtOnce: 1}
	old, _, err := s.InsertRun(t.Context(), newRun(w, "member:1", runAt), l)
	if err != nil {
		t.Fatal(err)
	}
	v2 := w
	v2.Version, v2.UpdatedAt = 2, runAt.Add(time.Second)
	if err := s.Update(t.Context(), v2, w, true, w.OwnerID, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Run(t.Context(), old.ID); err != nil || got.State != workflows.RunRunning {
		t.Errorf("a new version by the same owner keeps the old runs: %+v %v", got, err)
	}
	queued, _, err := s.InsertRun(t.Context(), newRun(v2, "member:2", runAt.Add(2*time.Second)), l)
	if err != nil || queued.State != workflows.RunQueued {
		t.Fatalf("queued: %+v %v", queued, err)
	}
	enqueued()
	taken := v2
	taken.OwnerID, taken.UpdatedAt = uuid.NewV7(), runAt.Add(time.Minute)
	if err := s.Update(t.Context(), taken, v2, false, uuid.UUID{}, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Run(t.Context(), old.ID); err != nil || got.State != workflows.RunFailed || got.Error != workflows.ErrorOwnerChanged {
		t.Errorf("the old version's run under a new owner: %+v %v", got, err)
	}
	if got, err := s.Run(t.Context(), queued.ID); err != nil || got.State != workflows.RunRunning {
		t.Errorf("the current version's queued run: %+v %v", got, err)
	}
	if got := enqueued(); !slices.Equal(got, []uuid.UUID{queued.ID}) {
		t.Errorf("enqueued %v", got)
	}
}

func overdue(t *testing.T, s workflows.Store, enqueued func() []uuid.UUID) {
	w := enabledWorkflow(t, s, memberDef)
	l := workflows.RunLimits{PerHour: 10, AtOnce: 1}
	running, _, err := s.InsertRun(t.Context(), newRun(w, "member:1", runAt), l)
	if err != nil {
		t.Fatal(err)
	}
	queued, _, err := s.InsertRun(t.Context(), newRun(w, "member:2", runAt), l)
	if err != nil || queued.State != workflows.RunQueued {
		t.Fatalf("queued: %+v %v", queued, err)
	}
	enqueued()
	if n, err := s.RequeueIdle(t.Context(), runAt, 10); err != nil || n != 0 {
		t.Errorf("a run moved at the time: %d %v", n, err)
	}
	if n, err := s.RequeueIdle(t.Context(), runAt.Add(time.Hour), 10); err != nil || n != 1 {
		t.Errorf("an idle run: %d %v", n, err)
	}
	if got := enqueued(); !slices.Equal(got, []uuid.UUID{running.ID}) {
		t.Errorf("requeued %v", got)
	}
	late := runAt.Add(workflows.RunTimeout)
	got, err := s.OverdueRuns(t.Context(), late.Add(-time.Second), 10)
	if err != nil || len(got) != 0 {
		t.Errorf("before the deadline: %v %v", ids(got), err)
	}
	got, err = s.OverdueRuns(t.Context(), late, 10)
	if err != nil || len(got) != 2 {
		t.Errorf("past the deadline: %v %v", ids(got), err)
	}
}

func retrying(t *testing.T, s workflows.Store) {
	w := enabledWorkflow(t, s, memberDef)
	l := workflows.RunLimits{PerHour: 10, AtOnce: 1}
	r, _, err := s.InsertRun(t.Context(), newRun(w, "member:1", runAt), l)
	if err != nil {
		t.Fatal(err)
	}
	failed := r
	failed.State, failed.Error, failed.EndedAt, failed.UpdatedAt = workflows.RunFailed, workflows.ErrorStepFailed, runAt, runAt.Add(time.Second)
	if err := s.MoveRun(t.Context(), failed, r, nil, workflows.RunEventOf(failed)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.InsertRun(t.Context(), newRun(w, "member:2", runAt.Add(time.Second)), l); err != nil {
		t.Fatal(err)
	}
	next := failed
	next.Error, next.EndedAt, next.UpdatedAt = "", time.Time{}, runAt.Add(time.Minute)
	got, err := s.RetryRun(t.Context(), next, failed, l)
	if err != nil || got.State != workflows.RunQueued {
		t.Errorf("a retry while the runs at once are full: %+v %v", got, err)
	}
	v2 := w
	v2.Version, v2.UpdatedAt = 2, runAt.Add(time.Hour)
	if err := s.Update(t.Context(), v2, w, true, w.OwnerID, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	r3, _, err := s.InsertRun(t.Context(), newRun(w, "member:3", runAt.Add(2*time.Second)), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	failed3 := r3
	failed3.State, failed3.Error, failed3.EndedAt = workflows.RunFailed, workflows.ErrorStepFailed, runAt.Add(3*time.Second)
	if err := s.MoveRun(t.Context(), failed3, r3, nil, workflows.RunEventOf(failed3)); err != nil {
		t.Fatal(err)
	}
	again := failed3
	again.Error, again.EndedAt = "", time.Time{}
	if _, err := s.RetryRun(t.Context(), again, failed3, workflows.RunLimits{PerHour: 10, AtOnce: 10}); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("a retry of a version that is no longer the workflow's: %v", err)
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

func openRuns(t *testing.T, s workflows.Store) {
	w := enabledWorkflow(t, s, memberDef)
	l := workflows.RunLimits{PerHour: 10, AtOnce: 1}
	running, _, err := s.InsertRun(t.Context(), newRun(w, "member:1", runAt), l)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.InsertRun(t.Context(), newRun(w, "member:2", runAt.Add(time.Minute)), l); err != nil {
		t.Fatal(err)
	}
	open, oldest, err := s.OpenRuns(t.Context())
	if err != nil || open[workflows.RunRunning] != 1 || open[workflows.RunQueued] != 1 || !oldest.Equal(running.UpdatedAt) {
		t.Errorf("open %v, oldest %v, %v; want one running since %v and one queued", open, oldest, err, running.UpdatedAt)
	}
	done := running
	done.State, done.EndedAt, done.UpdatedAt = workflows.RunSucceeded, runAt.Add(2*time.Minute), runAt.Add(2*time.Minute)
	if err := s.MoveRun(t.Context(), done, running, nil, workflows.RunEventOf(done)); err != nil {
		t.Fatal(err)
	}
	open, oldest, err = s.OpenRuns(t.Context())
	if err != nil || open[workflows.RunRunning] != 1 || open[workflows.RunQueued] != 0 || oldest.Before(done.UpdatedAt) {
		t.Errorf("after the first ended: open %v, oldest %v, %v; want the queued one running", open, oldest, err)
	}
}

// failuresSinceEnabled: the failed runs in a row count only runs that
// ended since the workflow was last enabled, so one paused after failures
// and enabled again counts its next failure as the first; a run from
// before, retried since and failed again, counts too.
func failuresSinceEnabled(t *testing.T, s workflows.Store) {
	w := enabledWorkflow(t, s, memberDef)
	l := workflows.RunLimits{PerHour: 50, AtOnce: 50}
	fail := func(key string, at time.Time) workflows.Run {
		t.Helper()
		r, _, err := s.InsertRun(t.Context(), newRun(w, key, at), l)
		if err != nil {
			t.Fatal(err)
		}
		failed := r
		failed.State, failed.Error, failed.EndedAt, failed.UpdatedAt = workflows.RunFailed, workflows.ErrorStepFailed, at.Add(time.Second), at.Add(time.Second)
		if err := s.MoveRun(t.Context(), failed, r, nil, workflows.RunEventOf(failed)); err != nil {
			t.Fatal(err)
		}
		return failed
	}
	first := fail("member:0", runAt)
	for i := 1; i < 3; i++ {
		fail(fmt.Sprintf("member:%d", i), runAt.Add(time.Duration(i)*time.Minute))
	}
	paused := w
	paused.Enabled, paused.UpdatedAt = false, runAt.Add(time.Hour)
	if err := s.Update(t.Context(), paused, w, false, uuid.UUID{}, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	renamed := paused
	renamed.Name, renamed.UpdatedAt = "Renamed", runAt.Add(90*time.Minute)
	if err := s.Update(t.Context(), renamed, paused, false, uuid.UUID{}, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	enabled := renamed
	enabled.Enabled, enabled.UpdatedAt = true, runAt.Add(2*time.Hour)
	if err := s.Update(t.Context(), enabled, renamed, false, uuid.UUID{}, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.FailedInARow(t.Context(), w.ID, w.ChannelID, 5); err != nil || n != 0 {
		t.Errorf("right after enabling: %d %v", n, err)
	}
	fail("member:later", runAt.Add(3*time.Hour))
	if n, err := s.FailedInARow(t.Context(), w.ID, w.ChannelID, 5); err != nil || n != 1 {
		t.Errorf("the first failure since enabling counts %d, %v; want 1", n, err)
	}
	failAgain(t, s, first, l)
	if n, err := s.FailedInARow(t.Context(), w.ID, w.ChannelID, 5); err != nil || n != 2 {
		t.Errorf("with a run from before retried and failed again: %d, %v; want 2", n, err)
	}
}

// failAgain retries the failed run first after the enabling and fails it again.
func failAgain(t *testing.T, s workflows.Store, first workflows.Run, l workflows.RunLimits) {
	t.Helper()
	retried := first
	retried.Error, retried.EndedAt, retried.UpdatedAt = "", time.Time{}, runAt.Add(4*time.Hour)
	retried, err := s.RetryRun(t.Context(), retried, first, l)
	if err != nil {
		t.Fatal(err)
	}
	again := retried
	again.State, again.Error, again.EndedAt, again.UpdatedAt = workflows.RunFailed, workflows.ErrorStepFailed, runAt.Add(5*time.Hour), runAt.Add(5*time.Hour)
	if err := s.MoveRun(t.Context(), again, retried, nil, workflows.RunEventOf(again)); err != nil {
		t.Fatal(err)
	}
}

// reclaiming: a retry claims a step that failed after it acted (dataLimit)
// with its effect id, so what it did is not done again; a step that failed
// otherwise gets the new one.
func reclaiming(t *testing.T, s workflows.Store) {
	for _, c := range []struct {
		code string
		kept bool
	}{{workflows.ErrorDataLimit, true}, {workflows.ErrorStepFailed, false}} {
		w := enabledWorkflow(t, s, memberDef)
		r, _, err := s.InsertRun(t.Context(), newRun(w, "member:1", runAt), workflows.RunLimits{PerHour: 10, AtOnce: 10})
		if err != nil {
			t.Fatal(err)
		}
		step := claiming(t, s, r)
		failedStep := step
		failedStep.State, failedStep.Error, failedStep.EndedAt = workflows.StepFailed, c.code, runAt.Add(time.Second)
		failed := r
		failed.State, failed.Error, failed.EndedAt, failed.UpdatedAt = workflows.RunFailed, c.code, runAt.Add(time.Second), runAt.Add(time.Second)
		if err := s.MoveRun(t.Context(), failed, r, []workflows.StepRun{failedStep}, workflows.RunEventOf(failed)); err != nil {
			t.Fatal(err)
		}
		next := failed
		next.State, next.Error, next.EndedAt, next.UpdatedAt = workflows.RunRunning, "", time.Time{}, runAt.Add(time.Minute)
		if _, err := s.RetryRun(t.Context(), next, failed, workflows.RunLimits{PerHour: 10, AtOnce: 10}); err != nil {
			t.Fatal(err)
		}
		again := step
		again.EffectID, again.StartedAt = uuid.NewV7(), runAt.Add(time.Minute)
		claimed, err := s.ClaimStep(t.Context(), r.ID, again)
		if err != nil || (claimed.EffectID == step.EffectID) != c.kept {
			t.Errorf("%s: claimed %+v, %v; the first effect kept: %v", c.code, claimed, err, c.kept)
		}
	}
}
