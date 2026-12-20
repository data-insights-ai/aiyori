// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// expiringData: the data of runs that ended before an expiry goes, in
// its channel or in every channel, a batch at a time, oldest first; a
// run not ended, one that ended later, and one a hold keeps (its channel,
// or a custodian who started it, whose own workflow ran it or whom its
// data names) keep theirs.
func expiringData(t *testing.T, s workflows.Store) {
	w, held := enabledWorkflow(t, s, memberDef), enabledWorkflow(t, s, memberDef)
	custodian := uuid.NewV7()
	ended := func(w workflows.Workflow, key string, at time.Time, data map[string]string) workflows.Run {
		t.Helper()
		return endedRun(t, s, w, key, at, data, uuid.UUID{})
	}
	before := runAt.Add(time.Hour)
	older := ended(w, "member:1", runAt.Add(time.Minute), map[string]string{"trigger.text": "first"})
	old := ended(w, "member:2", runAt.Add(2*time.Minute), map[string]string{"trigger.text": "second"})
	named := ended(w, "member:3", runAt.Add(3*time.Minute), map[string]string{"trigger.member": custodian.String()})
	later := ended(w, "member:4", before.Add(time.Minute), map[string]string{"trigger.text": "later"})
	open := ended(w, "member:5", time.Time{}, nil)
	// The oldest of all: without the hold on its channel, the batch of one
	// below would take it.
	inHeld := ended(held, "member:1", runAt, map[string]string{"trigger.text": "held"})
	byCustodian := endedRun(t, s, w, "member:6", runAt.Add(150*time.Second), map[string]string{"trigger.text": "theirs"}, custodian)
	// A run of the custodian's own workflow, which no data names.
	byOwner := func(r *workflows.Run) { r.PersonID = custodian }
	custodians := endedRunOf(t, s, w, "member:7", runAt.Add(170*time.Second), map[string]string{"trigger.text": "own"}, byOwner)
	holds := func(context.Context) (records.HeldScope, error) {
		return records.HeldScope{Channels: []uuid.UUID{held.ChannelID}, Custodians: []uuid.UUID{custodian}}, nil
	}
	n, err := s.ExpireRunData(t.Context(), records.Expiry{Before: before, Channel: uuid.NewV7()}, holds, 10)
	if err != nil || n != 0 {
		t.Errorf("another channel's expiry: %d %v", n, err)
	}
	n, err = s.ExpireRunData(t.Context(), records.Expiry{Before: before}, holds, 1)
	if err != nil || n != 1 || len(dataOf(t, s, older)) != 0 || len(dataOf(t, s, old)) == 0 {
		t.Errorf("a batch of one: %d %v; want the oldest emptied", n, err)
	}
	n, err = s.ExpireRunData(t.Context(), records.Expiry{Before: before, Channel: w.ChannelID}, holds, 10)
	if err != nil || n != 1 || len(dataOf(t, s, old)) != 0 {
		t.Errorf("the channel's expiry: %d %v; want the other old run emptied", n, err)
	}
	for what, r := range map[string]workflows.Run{
		"named a custodian": named, "a custodian started": byCustodian, "ended later": later, "not ended": open, "in a held channel": inHeld,
		"is the custodian's own": custodians,
	} {
		if len(dataOf(t, s, r)) == 0 {
			t.Errorf("a run that %s lost its data", what)
		}
	}
	if got, err := s.Run(t.Context(), older.ID); err != nil || got.State != workflows.RunSucceeded || !got.EndedAt.Equal(older.EndedAt) {
		t.Errorf("the emptied run's state and times: %+v %v", got, err)
	}
}

func dataOf(t *testing.T, s workflows.Store, r workflows.Run) map[string]string {
	t.Helper()
	got, err := s.Run(t.Context(), r.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got.Data
}

// retryingExpired: a failed run whose data expired is not retried, also
// when the sweep empties it between the retry's read and its move.
func retryingExpired(t *testing.T, s workflows.Store) {
	w := enabledWorkflow(t, s, memberDef)
	l := workflows.RunLimits{PerHour: 10, AtOnce: 10}
	r, _, err := s.InsertRun(t.Context(), newRun(w, "member:1", runAt), l)
	if err != nil {
		t.Fatal(err)
	}
	failed := r
	failed.State, failed.Error, failed.EndedAt, failed.UpdatedAt = workflows.RunFailed, workflows.ErrorStepFailed, runAt.Add(time.Minute), runAt.Add(time.Minute)
	if err := s.MoveRun(t.Context(), failed, r, nil, workflows.RunEventOf(failed)); err != nil {
		t.Fatal(err)
	}
	none := func(context.Context) (records.HeldScope, error) { return records.HeldScope{}, nil }
	if n, err := s.ExpireRunData(t.Context(), records.Expiry{Before: runAt.Add(time.Hour)}, none, 10); err != nil || n != 1 {
		t.Fatalf("expire: %d %v", n, err)
	}
	next := failed
	next.Error, next.UpdatedAt, next.EndedAt = "", runAt.Add(2*time.Hour), time.Time{}
	if _, err := s.RetryRun(t.Context(), next, failed, l); !errors.Is(err, workflows.ErrDataExpired) {
		t.Errorf("retry of a run read before its data expired: %v", err)
	}
}

// endedRun starts a run of w, by startedBy when not zero, and, with data,
// ends it at at with data; a run without data stays running.
func endedRun(t *testing.T, s workflows.Store, w workflows.Workflow, key string, at time.Time, data map[string]string, startedBy uuid.UUID) workflows.Run {
	t.Helper()
	return endedRunOf(t, s, w, key, at, data, func(r *workflows.Run) { r.StartedBy = startedBy })
}

// endedRunOf is endedRun with whose run it is set by who.
func endedRunOf(
	t *testing.T, s workflows.Store, w workflows.Workflow, key string, at time.Time, data map[string]string, who func(*workflows.Run),
) workflows.Run {
	t.Helper()
	start := newRun(w, key, runAt)
	who(&start)
	r, _, err := s.InsertRun(t.Context(), start, workflows.RunLimits{PerHour: 50, AtOnce: 50})
	if err != nil {
		t.Fatal(err)
	}
	if data == nil {
		return r
	}
	done := r
	done.State, done.Data, done.EndedAt, done.UpdatedAt = workflows.RunSucceeded, data, at, at
	if err := s.MoveRun(t.Context(), done, r, nil, workflows.RunEventOf(done)); err != nil {
		t.Fatal(err)
	}
	return done
}

// heldPersonRuns: a run of a person's own workflow has no channel, so a
// hold on a channel keeps its data when the run acted there: a place its
// version names, or one its data holds (a trigger's place).
func heldPersonRuns(t *testing.T, s workflows.Store) {
	held, free, ann := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	own := func(place uuid.UUID) workflows.Workflow {
		t.Helper()
		w := workflows.Workflow{
			ID: uuid.NewV7(), Scope: workflows.ScopePerson, OwnerID: ann, Name: "Digest " + place.String(), Enabled: true, Version: 1,
			Definition: []byte(`{"trigger":{"kind":"member","place":"` + free.String() + `"},"steps":[{"id":"a","kind":"post","place":"` +
				place.String() + `","text":"x"}]}`),
			CreatedAt: runAt.Add(-time.Hour), UpdatedAt: runAt.Add(-time.Hour),
		}
		if err := s.Insert(t.Context(), w, 50, workflows.Event{}); err != nil {
			t.Fatal(err)
		}
		return w
	}
	mine := func(r *workflows.Run) { r.PersonID = ann }
	at := runAt.Add(time.Minute)
	named := endedRunOf(t, s, own(held), "member:1", at, map[string]string{"trigger.text": "named"}, mine)
	elsewhere := own(free)
	inData := endedRunOf(t, s, elsewhere, "member:2", at, map[string]string{"trigger.place": held.String()}, mine)
	gone := endedRunOf(t, s, elsewhere, "member:3", at, map[string]string{"trigger.place": free.String()}, mine)
	holds := func(context.Context) (records.HeldScope, error) {
		return records.HeldScope{Channels: []uuid.UUID{held}}, nil
	}
	n, err := s.ExpireRunData(t.Context(), records.Expiry{Before: runAt.Add(time.Hour)}, holds, 10)
	if err != nil || n != 1 || len(dataOf(t, s, gone)) != 0 {
		t.Errorf("expired %d %v; want the run that acted only where no hold is emptied", n, err)
	}
	if len(dataOf(t, s, named)) == 0 || len(dataOf(t, s, inData)) == 0 {
		t.Error("a run that acted in a held channel lost its data")
	}
}
