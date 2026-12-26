// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// An ask waits for the people its step names while the step runs, as
// the app login may keep it: each finds it, one who answered no longer,
// and none once the step set nobody.
func TestAnAskWaitsForItsPeopleWhileItsStepRuns(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}), &workflowstest.Queue{}, &audittest.Recorder{})
	w := storedWorkflow(t, store, definition)
	r, _, err := store.InsertRun(t.Context(), runOf(w, "member:1"), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	message := uuid.NewV7()
	if _, err := store.ClaimStep(t.Context(), r.ID, workflows.StepRun{
		Path: "/steps/0", StepID: "a", Kind: "ask", State: workflows.StepRunning, EffectID: message, StartedAt: runsAt,
	}); err != nil {
		t.Fatal(err)
	}
	ada, bob := uuid.NewV7(), uuid.NewV7()
	asked := workflows.Asked{MessageID: message, RunID: r.ID, ChannelID: w.ChannelID, AccountID: uuid.NewV7(), CreatedAt: runsAt, ExpiresAt: runsAt.Add(time.Hour)}
	if err := store.SetAsked(t.Context(), asked, []uuid.UUID{ada, bob}); err != nil {
		t.Fatal(err)
	}
	got, err := store.AskedOf(t.Context(), ada, w.ChannelID, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(got) != 1 || got[0].MessageID != message || got[0].RunID != r.ID {
		t.Fatalf("what waits for Ada: %+v, %v", got, err)
	}
	if elsewhere, err := store.AskedOf(t.Context(), ada, uuid.NewV7(), time.Time{}, uuid.UUID{}, 10); err != nil || len(elsewhere) != 0 {
		t.Errorf("in another channel: %+v, %v", elsewhere, err)
	}
	if err := store.SetAsked(t.Context(), asked, []uuid.UUID{bob}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AskedOne(t.Context(), ada, message); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("Ada answered, yet it waits: %v", err)
	}
	if one, err := store.AskedOne(t.Context(), bob, message); err != nil || one.MessageID != message {
		t.Errorf("what waits for Bob: %+v, %v", one, err)
	}
	if err := store.SetAsked(t.Context(), asked, nil); err != nil {
		t.Fatal(err)
	}
	if left, err := store.AskedOf(t.Context(), bob, uuid.UUID{}, time.Time{}, uuid.UUID{}, 10); err != nil || len(left) != 0 {
		t.Errorf("after the step: %+v, %v", left, err)
	}
}

// An ask in a branch of a parallel step waits while the branch is at it,
// though the run's own position is the parallel step.
func TestAnAskInAParallelBranchWaitsForItsPeople(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}), &workflowstest.Queue{}, &audittest.Recorder{})
	w := storedWorkflow(t, store, definition)
	run := runOf(w, "member:1")
	const branch, at = "/steps/0/branches/1", "/steps/0/branches/1/steps/0"
	run.Data[workflows.BranchKey(branch)] = at
	r, _, err := store.InsertRun(t.Context(), run, workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	message := uuid.NewV7()
	if _, err := store.ClaimStep(t.Context(), r.ID, workflows.StepRun{
		Path: at, StepID: "b", Kind: "ask", State: workflows.StepRunning, EffectID: message, StartedAt: runsAt,
	}); err != nil {
		t.Fatal(err)
	}
	ada := uuid.NewV7()
	asked := workflows.Asked{MessageID: message, RunID: r.ID, ChannelID: w.ChannelID, AccountID: uuid.NewV7(), CreatedAt: runsAt, ExpiresAt: runsAt.Add(time.Hour)}
	if err := store.SetAsked(t.Context(), asked, []uuid.UUID{ada}); err != nil {
		t.Fatal(err)
	}
	got, err := store.AskedOf(t.Context(), ada, uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(got) != 1 || got[0].MessageID != message {
		t.Fatalf("what waits for Ada: %+v, %v", got, err)
	}
	one, err := store.AskedOne(t.Context(), ada, message)
	if err != nil || one.MessageID != message {
		t.Errorf("the ask in the branch: %+v, %v", one, err)
	}
}

// A call's question is no effect of its own: it waits while its step runs,
// its answer wakes that step's run, and the step finds its questions.
func TestACallsQuestionStandsForItsStep(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}), &workflowstest.Queue{}, &audittest.Recorder{})
	w := storedWorkflow(t, store, definition)
	r, _, err := store.InsertRun(t.Context(), runOf(w, "member:1"), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	effect, message, ada := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	if _, err := store.ClaimStep(t.Context(), r.ID, workflows.StepRun{
		Path: "/steps/0", StepID: "a", Kind: "connector", State: workflows.StepRunning, EffectID: effect, StartedAt: runsAt,
	}); err != nil {
		t.Fatal(err)
	}
	asked := workflows.Asked{
		MessageID: message, EffectID: effect, RunID: r.ID, ChannelID: w.ChannelID, AccountID: uuid.NewV7(), CreatedAt: runsAt, ExpiresAt: runsAt.Add(time.Hour),
	}
	if err := store.SetAsked(t.Context(), asked, []uuid.UUID{ada}); err != nil {
		t.Fatal(err)
	}
	if one, err := store.AskedOne(t.Context(), ada, message); err != nil || one.MessageID != message {
		t.Errorf("what waits for Ada: %+v, %v", one, err)
	}
	if got, err := store.Questions(t.Context(), r.ID, effect); err != nil || len(got) != 1 || got[0] != message {
		t.Errorf("the step's questions: %v, %v", got, err)
	}
	if woke, err := store.WakeStep(t.Context(), message, runsAt); err != nil || !woke {
		t.Errorf("the answer woke %v, %v", woke, err)
	}
	if woke, err := store.WakeStep(t.Context(), effect, runsAt); err != nil || !woke {
		t.Errorf("the call's end woke %v, %v", woke, err)
	}
	if err := store.SetAsked(t.Context(), asked, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Questions(t.Context(), r.ID, effect); err != nil || len(got) != 0 {
		t.Errorf("after it: %v, %v", got, err)
	}
}

// Jobs that note one question at once agree on its message; one known to
// ask no more is passed over, and another question is its own. The held
// run has both wait at once: jobs that read what is noted before
// they wait would each note their own.
func TestJobsNoteAQuestionOnce(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}), &workflowstest.Queue{}, &audittest.Recorder{})
	w := storedWorkflow(t, store, definition)
	r, _, err := store.InsertRun(t.Context(), runOf(w, "member:1"), workflows.RunLimits{PerHour: 10, AtOnce: 10})
	if err != nil {
		t.Fatal(err)
	}
	effect, ada := uuid.NewV7(), uuid.NewV7()
	note := func(after time.Duration, key string, before ...uuid.UUID) uuid.UUID {
		id, err := store.NoteQuestion(t.Context(), workflows.Asked{
			MessageID: chat.MessageIDAt(runsAt.Add(after), key), EffectID: effect, RunID: r.ID, ChannelID: w.ChannelID, AccountID: uuid.NewV7(),
			CreatedAt: runsAt, ExpiresAt: runsAt.Add(time.Hour),
		}, []uuid.UUID{ada}, before)
		if err != nil {
			t.Error(err)
		}
		return id
	}
	run := hold(t, pool)
	if _, err := run.Exec(t.Context(), "SELECT 1 FROM workflows.runs WHERE id = $1 FOR UPDATE", r.ID); err != nil {
		t.Fatal(err)
	}
	ids := make([]uuid.UUID, 2)
	var jobs sync.WaitGroup
	for i := range ids {
		jobs.Go(func() { ids[i] = note(time.Duration(i)*time.Second, "one") })
	}
	testdb.AwaitLockWait(t, pool, len(ids))
	if err := run.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	jobs.Wait()
	if slices.ContainsFunc(ids, func(id uuid.UUID) bool { return id != ids[0] }) {
		t.Errorf("two jobs noted %v", ids)
	}
	other, again := note(0, "two"), note(time.Minute, "one", ids[0])
	if other != chat.MessageIDAt(runsAt, "two") || again != chat.MessageIDAt(runsAt.Add(time.Minute), "one") {
		t.Errorf("another question noted %v, the first again %v", other, again)
	}
	if got, err := store.Questions(t.Context(), r.ID, effect); err != nil || len(got) != 3 {
		t.Errorf("the step's questions: %v, %v", got, err)
	}
}
