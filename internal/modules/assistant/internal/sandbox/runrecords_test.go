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
	runRecords := sandbox.NewRunRecords(recorder, held(records.HeldScope{}), accounts{})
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
	for run := range runRecords.RunsBy(t.Context(), bob) {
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
	runRecords := sandbox.NewRunRecords(recorder, held(records.HeldScope{Channels: []uuid.UUID{channel}, Custodians: []uuid.UUID{custodian}}), accounts{})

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

// accounts is identity as the sweep asks it: the accounts it knows.
type accounts []identity.User

func (a accounts) AccountsOf(_ context.Context, ids []uuid.UUID) ([]identity.User, error) {
	var out []identity.User
	for _, u := range a {
		if slices.Contains(ids, u.ID) {
			out = append(out, u)
		}
	}
	return out, nil
}

// An erasure under a hold keeps who asked; once the hold is released the
// sweep makes the erased person's runs name nobody, and leaves those of a
// person still here and of an assistant, which has no address.
func TestTheSweepFinishesAnErasureAHoldHeldBack(t *testing.T) {
	recorder := assistanttest.NewRuns()
	ada, bob, bot, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for _, person := range []uuid.UUID{ada, bob, bot} {
		run := runs.Run{ID: uuid.NewV7(), RequestedBy: person, ChannelID: channel, StartedAt: time.Now(), Usage: runs.Usage{Model: "m", InputTokens: 10}}
		if _, err := recorder.StartRun(t.Context(), run, 100); err != nil {
			t.Fatal(err)
		}
	}
	known := accounts{
		{ID: ada, Kind: identity.KindPerson}, {ID: bob, Kind: identity.KindPerson, Email: "bob@example.org"}, {ID: bot, Kind: identity.KindAssistant},
	}
	underHold := sandbox.NewRunRecords(recorder, held(records.HeldScope{Channels: []uuid.UUID{channel}, Custodians: []uuid.UUID{}}), known)
	kept, err := underHold.Forget(t.Context(), ada)
	if err != nil || kept != 1 {
		t.Fatalf("erasure under the hold kept %d, %v", kept, err)
	}
	n, err := underHold.ForgetErased(t.Context())
	if err != nil || n != 0 {
		t.Errorf("the sweep under the hold forgot %d, %v", n, err)
	}

	released := sandbox.NewRunRecords(recorder, held(records.HeldScope{Channels: []uuid.UUID{}, Custodians: []uuid.UUID{}}), known)
	n, err = released.ForgetErased(t.Context())
	if err != nil || n != 1 {
		t.Errorf("the sweep after the release forgot %d, %v; want ada's run", n, err)
	}
	for person, want := range map[uuid.UUID]int{ada: 0, bob: 1, bot: 1} {
		got := 0
		for range released.RunsBy(t.Context(), person) {
			got++
		}
		if got != want {
			t.Errorf("%v asked for %d runs after the sweep, want %d", person, got, want)
		}
	}
}
