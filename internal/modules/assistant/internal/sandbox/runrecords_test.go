// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sandbox_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
)

// A person's runs are exported, and forgotten when the account goes or
// their retention ends; a forgotten run keeps its sums for billing.
func TestRunsNameWhoAskedOnlyAsLongAsNeeded(t *testing.T) {
	recorder := assistanttest.NewRuns()
	runRecords := sandbox.NewRunRecords(recorder, held(records.HeldScope{}), people{}, false)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	start := time.Date(2016, 1, 4, 9, 0, 0, 0, time.UTC)
	for i, person := range []uuid.UUID{ada, ada, bob} {
		run := runs.Run{ID: uuid.NewV7(), RequestedBy: person, StartedAt: start.AddDate(i*5, 0, 0), Usage: runs.Usage{Model: "m", InputTokens: 10}}
		if _, err := recorder.StartRun(t.Context(), run, 100); err != nil {
			t.Fatal(err)
		}
	}
	n := 0
	for run, err := range runRecords.RunsBy(t.Context(), ada) {
		if err != nil || run.RequestedBy != ada {
			t.Fatalf("export: %+v, %v", run, err)
		}
		n++
	}
	if n != 2 {
		t.Errorf("exported %d runs, want 2", n)
	}
	forgotten, err := runRecords.ForgetBefore(t.Context(), start.AddDate(4, 0, 0))
	if err != nil || forgotten != 1 {
		t.Errorf("ForgetBefore = %d, %v; want the oldest", forgotten, err)
	}
	if _, err := runRecords.Forget(t.Context(), bob); err != nil {
		t.Fatal(err)
	}
	for run, err := range runRecords.RunsBy(t.Context(), bob) {
		if err != nil {
			t.Fatal(err)
		}
		t.Errorf("a deleted account still asked for %v", run.ID)
	}
}

// held is a sandbox.Holds whose holds keep scope.
func held(scope records.HeldScope) sandbox.Holds {
	return func(context.Context) (records.HeldScope, error) { return scope, nil }
}

// An erasure and retention leave who asked on the runs a legal hold keeps,
// those in a held channel and those of a custodian, and the erasure says
// how many it kept.
func TestRunsALegalHoldKeepsNameWhoAsked(t *testing.T) {
	recorder := assistanttest.NewRuns()
	ada, custodian, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	start := time.Date(2016, 1, 4, 9, 0, 0, 0, time.UTC)
	ask := func(person, in uuid.UUID) runs.Run {
		run := runs.Run{ID: uuid.NewV7(), RequestedBy: person, ChannelID: in, StartedAt: start, Usage: runs.Usage{Model: "m", InputTokens: 10}}
		if _, err := recorder.StartRun(t.Context(), run, 100); err != nil {
			t.Fatal(err)
		}
		return run
	}
	inHeld, elsewhere, ofCustodian := ask(ada, channel), ask(ada, uuid.NewV7()), ask(custodian, uuid.NewV7())
	runRecords := sandbox.NewRunRecords(recorder, held(records.HeldScope{Channels: []uuid.UUID{channel}, Custodians: []uuid.UUID{custodian}}), people{}, false)

	kept, err := runRecords.Forget(t.Context(), ada)
	if err != nil || kept != 1 {
		t.Errorf("Forget kept %d, %v; want the run in the held channel", kept, err)
	}
	kept, err = runRecords.Forget(t.Context(), custodian)
	if err != nil || kept != 1 {
		t.Errorf("Forget kept %d of the custodian's, %v", kept, err)
	}
	forgotten, err := runRecords.ForgetBefore(t.Context(), start.Add(time.Hour))
	if err != nil || forgotten != 0 {
		t.Errorf("ForgetBefore = %d, %v; want none held forgotten", forgotten, err)
	}
	for _, want := range []runs.Run{inHeld, ofCustodian} {
		got, err := recorder.Run(t.Context(), want.ID)
		if err != nil || got.RequestedBy != want.RequestedBy {
			t.Errorf("held run %v names %v, %v; want %v", want.ID, got.RequestedBy, err, want.RequestedBy)
		}
	}
	got, err := recorder.Run(t.Context(), elsewhere.ID)
	if err != nil || got.RequestedBy != (uuid.UUID{}) {
		t.Errorf("the unheld run names %v, %v", got.RequestedBy, err)
	}
}

// people is identity as the sweep asks it: the erased accounts it lists
// and the accounts it knows.
type people struct {
	erased []uuid.UUID
	known  []identity.User
}

func (p people) ErasedAfter(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	ids := slices.DeleteFunc(slices.Clone(p.erased), func(id uuid.UUID) bool { return id.Compare(after) <= 0 })
	slices.SortFunc(ids, uuid.UUID.Compare)
	return ids[:min(limit, len(ids))], nil
}

func (p people) AccountsOf(_ context.Context, ids []uuid.UUID) ([]identity.User, error) {
	var out []identity.User
	for _, u := range p.known {
		if slices.Contains(ids, u.ID) {
			out = append(out, u)
		}
	}
	return out, nil
}

// asked starts a run each person asked for in channel.
func asked(t *testing.T, recorder *assistanttest.Runs, channel uuid.UUID, persons ...uuid.UUID) {
	t.Helper()
	for _, person := range persons {
		run := runs.Run{ID: uuid.NewV7(), RequestedBy: person, ChannelID: channel, StartedAt: time.Now(), Usage: runs.Usage{Model: "m", InputTokens: 10}}
		if _, err := recorder.StartRun(t.Context(), run, 100); err != nil {
			t.Fatal(err)
		}
	}
}

// countRuns is how many runs person asked for, as their export reads them.
func countRuns(t *testing.T, r *sandbox.RunRecords, person uuid.UUID) int {
	t.Helper()
	n := 0
	for _, err := range r.RunsBy(t.Context(), person) {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	return n
}

// An erasure under a hold keeps who asked; once the hold is released the
// sweep, reading identity's erased accounts two at a time, makes the runs
// of all five erased people name nobody and leaves a living person's.
func TestTheSweepFinishesTheErasuresAHoldHeldBack(t *testing.T) {
	recorder := assistanttest.NewRuns()
	channel, bob := uuid.NewV7(), uuid.NewV7()
	gone := []uuid.UUID{uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()}
	asked(t, recorder, channel, append(slices.Clone(gone), bob)...)
	identityNow := people{erased: gone}
	underHold := sandbox.NewRunRecords(recorder, held(records.HeldScope{Channels: []uuid.UUID{channel}, Custodians: []uuid.UUID{}}), identityNow, false)
	sandbox.SetPage(underHold, 2)
	for _, person := range gone {
		kept, err := underHold.Forget(t.Context(), person)
		if err != nil || kept != 1 {
			t.Fatalf("erasure under the hold kept %d, %v", kept, err)
		}
	}
	n, err := underHold.ForgetErased(t.Context())
	if err != nil || n != 0 {
		t.Errorf("the sweep under the hold forgot %d, %v", n, err)
	}

	released := sandbox.NewRunRecords(recorder, held(records.HeldScope{Channels: []uuid.UUID{}, Custodians: []uuid.UUID{}}), identityNow, false)
	sandbox.SetPage(released, 2)
	n, err = released.ForgetErased(t.Context())
	if err != nil || n != len(gone) {
		t.Errorf("the sweep after the release forgot %d, %v; want the %d erased people's runs", n, err, len(gone))
	}
	for _, person := range gone {
		if got := countRuns(t, released, person); got != 0 {
			t.Errorf("an erased person still asked for %d runs", got)
		}
	}
	if got := countRuns(t, released, bob); got != 1 {
		t.Errorf("bob asked for %d runs, want his one", got)
	}
}

// A demo instance deletes an erased visitor's account for good: its sweep
// also finds the requesters identity no longer knows, over more than one
// page, but leaves a person still here and an assistant, which has no
// address. Elsewhere identity deletes no account, and the sweep reads its
// list alone.
func TestADemoSweepFindsTheVisitorsIdentityDeleted(t *testing.T) {
	recorder := assistanttest.NewRuns()
	bob, bot := uuid.NewV7(), uuid.NewV7()
	visitors := []uuid.UUID{uuid.NewV7(), uuid.NewV7(), uuid.NewV7()}
	asked(t, recorder, uuid.NewV7(), append(slices.Clone(visitors), bob, bot)...)
	identityNow := people{known: []identity.User{
		{ID: bob, Kind: identity.KindPerson, Email: "bob@example.org"}, {ID: bot, Kind: identity.KindAssistant},
	}}
	noHold := held(records.HeldScope{Channels: []uuid.UUID{}, Custodians: []uuid.UUID{}})

	elsewhere := sandbox.NewRunRecords(recorder, noHold, identityNow, false)
	n, err := elsewhere.ForgetErased(t.Context())
	if err != nil || n != 0 {
		t.Errorf("a sweep that is no demo's forgot %d, %v", n, err)
	}
	demo := sandbox.NewRunRecords(recorder, noHold, identityNow, true)
	sandbox.SetPage(demo, 2)
	n, err = demo.ForgetErased(t.Context())
	if err != nil || n != len(visitors) {
		t.Errorf("the demo's sweep forgot %d, %v; want the visitors' runs", n, err)
	}
	for person, want := range map[uuid.UUID]int{bob: 1, bot: 1, visitors[0]: 0} {
		if got := countRuns(t, demo, person); got != want {
			t.Errorf("%v asked for %d runs, want %d", person, got, want)
		}
	}
}

// Without identity the sweep refuses rather than keep erased accounts
// named unnoticed.
func TestTheSweepRefusesWithoutIdentity(t *testing.T) {
	r := sandbox.NewRunRecords(assistanttest.NewRuns(), held(records.HeldScope{}), nil, false)
	_, err := r.ForgetErased(t.Context())
	if err == nil {
		t.Error("a sweep without identity")
	}
}
