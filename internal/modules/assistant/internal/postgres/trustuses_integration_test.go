// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Two calls under one rule with one call left in its hour, which the api
// counts (the work role only reads the count): both queue on
// the rule's lock, and once it is free one runs and the other asks. Without
// the lock neither would wait, and AwaitLockWait fails.
func TestTwoCallsAtOnceNeverBothTakeTheLastUse(t *testing.T) {
	app, name := testdb.New(t)
	pool := testdb.Pool(t, name, "aiyori_app")
	api := postgres.NewHooks(app, outbox.NewWriter(outbox.Table(app), nil), &resumedJobs{})
	counts := postgres.NewHooks(pool, outbox.NewWriter(outbox.Table(pool), nil), &resumedJobs{})
	at := time.Now().UTC()
	rule := hooks.Hook{ID: uuid.NewV7(), Scope: hooks.ScopePerson, OwnerID: uuid.NewV7(), Name: "all", Action: hooks.ActionTrust, Mode: hooks.ModeActive,
		Trust: hooks.Trust{Level: runs.LevelAll}, CreatedAt: at}
	err := api.InsertHook(t.Context(), rule, assistant.Event{Type: assistant.HookChanged, ID: rule.ID, Scope: string(rule.Scope), OwnerID: rule.OwnerID})
	if err != nil {
		t.Fatal(err)
	}
	caps := runs.Caps{Calls: 2, External: 10}
	// Only the api writes the count: the work role reads it.
	workPool := testdb.Pool(t, name, "aiyori_work")
	work := postgres.NewHooks(workPool, outbox.NewWriter(outbox.Table(workPool), nil), &resumedJobs{})
	if _, _, err := work.UseWithin(t.Context(), rule.ID, at, 0, caps); err == nil {
		t.Error("the work role counted a use")
	}
	if ok, _, err := work.Within(t.Context(), rule.ID, at, 0, caps); err != nil || !ok {
		t.Errorf("the work role reads the count: %v %v", ok, err)
	}
	if ok, _, err := counts.UseWithin(t.Context(), rule.ID, at, 0, caps); err != nil || !ok {
		t.Fatalf("the first call: %v %v", ok, err)
	}

	held, err := pool.Pool().Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Rollback(context.Background()) })
	if _, err := held.Exec(t.Context(), "SELECT pg_advisory_xact_lock(hashtextextended('assistant.trust_uses:' || $1::uuid::text, 0))", rule.ID); err != nil {
		t.Fatal(err)
	}
	// Only a lock that never frees reaches the deadline, however busy the
	// machine.
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var done sync.WaitGroup
	oks := make([]bool, 2)
	errs := make([]error, 2)
	for i := range 2 {
		done.Go(func() { oks[i], _, errs[i] = counts.UseWithin(ctx, rule.ID, at, 0, caps) })
	}
	// pg_stat_activity shows a session's waits to its own login.
	testdb.AwaitLockWait(t, pool, 2)
	if err := held.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	done.Wait()
	if errs[0] != nil || errs[1] != nil || oks[0] == oks[1] {
		t.Errorf("both or neither took the last use: %v %v", oks, errs)
	}
}
