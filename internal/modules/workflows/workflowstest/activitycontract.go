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

const quietDef = `{"trigger":{"kind":"quiet"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`

// heard counts message id of at for w's quiet trigger.
func heard(t *testing.T, s workflows.Store, w workflows.Workflow, id uuid.UUID, at, since time.Time) {
	t.Helper()
	err := s.HeardQuiet(t.Context(), workflows.Quiet{
		WorkflowID: w.ID, ChannelID: w.ChannelID, Version: w.Version, LastID: id, LastAt: at,
		Quiet: 10 * time.Minute, MinMessages: 2, MaxWait: time.Hour,
	}, since)
	if err != nil {
		t.Fatal(err)
	}
}

// quietPlaces: a quiet trigger counts each message once, fires once its
// place was quiet, and starts anew after it fired, for a new version and
// after since.
func quietPlaces(t *testing.T, s workflows.Store) {
	w := enabledWorkflow(t, s, quietDef)
	var ids []uuid.UUID
	hear := func(id uuid.UUID, at, since time.Time) {
		t.Helper()
		heard(t, s, w, id, at, since)
	}
	for i := range 3 {
		ids = append(ids, uuid.NewV7())
		hear(ids[i], runAt.Add(time.Duration(i)*time.Minute), runAt)
		hear(ids[i], runAt.Add(time.Duration(i)*time.Minute), runAt)
	}
	var fired []workflows.Quiet
	fire := func(_ workflows.Workflow, q workflows.Quiet) ([]workflows.Start, error) {
		fired = append(fired, q)
		return []workflows.Start{{Run: newRun(w, "quiet:"+q.LastID.String(), runAt), Limits: workflows.RunLimits{PerHour: 10, AtOnce: 10}}}, nil
	}
	due := func(at time.Time, skip ...uuid.UUID) (uuid.UUID, int) {
		t.Helper()
		id, started, err := s.DueQuiet(t.Context(), at, skip, fire)
		if err != nil {
			t.Fatal(err)
		}
		return id, len(started)
	}
	if id, _ := due(runAt.Add(11 * time.Minute)); id != (uuid.UUID{}) {
		t.Fatal("fired before the place was quiet")
	}
	at := runAt.Add(12 * time.Minute)
	if id, _ := due(at, w.ID); id != (uuid.UUID{}) {
		t.Fatal("fired a skipped workflow")
	}
	failure := errors.New("no")
	id, _, err := s.DueQuiet(t.Context(), at, nil, func(workflows.Workflow, workflows.Quiet) ([]workflows.Start, error) { return nil, failure })
	if !errors.Is(err, failure) || id != w.ID {
		t.Fatalf("a failure to fire: %v, %v", id, err)
	}
	if id, n := due(at); id != w.ID || n != 1 {
		t.Fatalf("fired %v with %d runs", id, n)
	}
	if q := fired[0]; !slices.Equal(q.MessageIDs, ids[:2]) || q.LastID != ids[2] || !q.FirstAt.Equal(runAt) || !q.LastAt.Equal(runAt.Add(2*time.Minute)) {
		t.Errorf("fired with %+v", q)
	}
	// Delivered again after it fired, and one new message: nothing is due.
	hear(ids[2], runAt.Add(2*time.Minute), runAt)
	hear(uuid.NewV7(), at, runAt)
	if id, _ := due(at.Add(24 * time.Hour)); id != (uuid.UUID{}) {
		t.Error("fired again with one new message")
	}
	// It was paused meanwhile: the message from before counts no more.
	resumed := at.Add(time.Minute)
	hear(uuid.NewV7(), resumed, resumed)
	if id, _ := due(at.Add(24 * time.Hour)); id != (uuid.UUID{}) {
		t.Error("a message from before since counted")
	}
}

// quietVersions: a count of a version that is no longer the workflow's
// fires nothing and is dropped.
func quietVersions(t *testing.T, s workflows.Store) {
	w := enabledWorkflow(t, s, quietDef)
	err := s.HeardQuiet(t.Context(), workflows.Quiet{
		WorkflowID: w.ID, ChannelID: w.ChannelID, Version: w.Version + 1, LastID: uuid.NewV7(), LastAt: runAt, Quiet: time.Minute, MinMessages: 1, MaxWait: time.Hour,
	}, runAt)
	if err != nil {
		t.Fatal(err)
	}
	fire := func(workflows.Workflow, workflows.Quiet) ([]workflows.Start, error) {
		t.Error("a stale count fired")
		return nil, nil
	}
	for i, want := range []uuid.UUID{w.ID, {}} {
		id, started, err := s.DueQuiet(t.Context(), runAt.Add(time.Hour), nil, fire)
		if err != nil || id != want || len(started) != 0 {
			t.Errorf("claim %d: %v, %v, %v", i, id, started, err)
		}
	}
}

// standingForms: one form per workflow and place, found by its message
// and listed also after its workflow went.
func standingForms(t *testing.T, s workflows.Store) {
	w := enabledWorkflow(t, s, memberDef)
	form := workflows.Form{WorkflowID: w.ID, ChannelID: w.ChannelID, Version: w.Version, MessageID: uuid.NewV7(), CreatedAt: runAt}
	kept, err := s.OpenForm(t.Context(), form)
	if err != nil || kept.MessageID != form.MessageID || kept.PosterID != (uuid.UUID{}) {
		t.Fatalf("opened %+v, %v", kept, err)
	}
	second := form
	second.MessageID = uuid.NewV7()
	kept, err = s.OpenForm(t.Context(), second)
	if err != nil || kept.MessageID != form.MessageID {
		t.Fatalf("opened again %+v, %v; want the first", kept, err)
	}
	poster := uuid.NewV7()
	if err := s.FormPosted(t.Context(), form.MessageID, poster); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(t.Context(), w.ID, NoHolds, workflows.Event{ChannelID: w.ChannelID, WorkflowID: w.ID}); err != nil {
		t.Fatal(err)
	}
	mine := func(f workflows.Form) bool { return f.MessageID == form.MessageID && f.PosterID == poster }
	list, err := s.Forms(t.Context(), uuid.UUID{}, 1000)
	if err != nil || !slices.ContainsFunc(list, mine) {
		t.Errorf("listed %+v, %v", list, err)
	}
	got, err := s.FormOf(t.Context(), form.MessageID)
	if err != nil || !mine(got) {
		t.Errorf("by its message %+v, %v", got, err)
	}
	if err := s.DeleteForm(t.Context(), form.MessageID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FormOf(t.Context(), form.MessageID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("after its deletion: %v", err)
	}
}
