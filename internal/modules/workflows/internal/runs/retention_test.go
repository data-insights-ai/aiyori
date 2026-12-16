// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// The sweep empties the data of runs that ended before their channel's
// retention and counts them; the run, its state and its steps stay.
// Without the holds nothing goes: what a hold keeps must never go.
func TestTheSweepEmptiesTheDataOfEndedRuns(t *testing.T) {
	w := newWorld(t)
	wf := w.create(commandPost)
	started, err := w.runs.Start(w.as(w.member), wf.ID, "deploy now")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	sweep := module.Retention{Now: w.now.Add(48 * time.Hour), Expiries: []records.Expiry{{Before: w.now.Add(24 * time.Hour)}}}
	if _, err := w.runs.Retain(context.Background(), sweep); err == nil {
		t.Error("data expired without the holds")
	}
	if len(w.run(started.ID).Data) == 0 {
		t.Fatal("the data went without the holds")
	}
	w.runs = runs.NewService(runs.Ports{
		Store: w.store, Definitions: w.defs, Chat: w.chat, Accounts: w.accounts, Audit: w.audit,
		Now: func() time.Time { return w.now }, Limits: workflows.RunLimits{PerHour: 120, AtOnce: 10},
		Held: func(context.Context) (records.HeldScope, error) { return records.HeldScope{}, nil },
	})
	removed, err := w.runs.Retain(context.Background(), sweep)
	if err != nil || removed["workflowRunData"] != 1 {
		t.Fatalf("removed %v, %v", removed, err)
	}
	if d := w.run(started.ID); len(d.Data) != 0 || d.State != workflows.RunSucceeded || len(d.Steps) != 2 {
		t.Errorf("the run after the sweep: %+v", d)
	}
}

// A hold that cannot be read stops the sweep with its error.
func TestTheSweepStopsWhenTheHoldsCannotBeRead(t *testing.T) {
	w := newWorld(t)
	down := errors.New("holds are down")
	w.runs = runs.NewService(runs.Ports{
		Store: w.store, Definitions: w.defs, Chat: w.chat, Accounts: w.accounts, Audit: w.audit,
		Now: func() time.Time { return w.now }, Held: func(context.Context) (records.HeldScope, error) { return records.HeldScope{}, down },
	})
	_, err := w.runs.Retain(context.Background(), module.Retention{Expiries: []records.Expiry{{Before: w.now, Channel: uuid.NewV7()}}})
	if !errors.Is(err, down) {
		t.Errorf("the sweep: %v; want the holds' error", err)
	}
}

// A failed run whose data the sweep emptied is not retried: its steps
// would read nothing. The problem says to start a new run.
func TestAFailedRunWhoseDataExpiredIsNotRetried(t *testing.T) {
	w := newWorld(t)
	w.runs = runs.NewService(runs.Ports{
		Store: w.store, Definitions: w.defs, Chat: w.chat, Accounts: w.accounts, Audit: w.audit,
		Now: func() time.Time { return w.now }, Limits: workflows.RunLimits{PerHour: 120, AtOnce: 10},
		Held: func(context.Context) (records.HeldScope, error) { return records.HeldScope{}, nil },
	})
	wf := w.create(fmt.Sprintf(assistantStep, w.bot))
	started, err := w.runs.Start(w.as(w.member), wf.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	w.work()
	if d := w.run(started.ID); d.State != workflows.RunFailed {
		t.Fatalf("the run: %s", d.State)
	}
	sweep := module.Retention{Expiries: []records.Expiry{{Before: w.now.Add(time.Hour)}}}
	if _, err := w.runs.Retain(context.Background(), sweep); err != nil {
		t.Fatal(err)
	}
	_, err = w.runs.Retry(w.as(w.owner), started.ID)
	if !errors.Is(err, workflows.ErrDataExpired) || !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("retry: %v; want the data expired, a conflict", err)
	}
}
