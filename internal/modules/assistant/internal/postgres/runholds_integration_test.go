// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// noHolds is a sandbox.Holds with no hold in force.
func noHolds(context.Context) (records.HeldScope, error) {
	return records.HeldScope{Channels: []uuid.UUID{}, Custodians: []uuid.UUID{}}, nil
}

// A hold that commits while an erasure waits for the holds lock keeps the
// runs it covers: the erasure reads the holds only once it has the lock,
// in the transaction that forgets.
func TestAHoldPlacedWhileAnErasureWaitsKeepsTheRun(t *testing.T) {
	pool, _ := testdb.New(t)
	ctx := context.Background()
	store := postgres.NewStore(pool)
	ada, channel := uuid.NewV7(), uuid.NewV7()
	run := runs.Run{
		ID: uuid.NewV7(), AssistantID: uuid.NewV7(), ChannelID: channel, MessageID: uuid.NewV7(), RequestedBy: ada,
		Trigger: runs.TriggerMention, Payer: runs.PayerChannel, State: chat.AnswerWriting, StartedAt: time.Now(),
	}
	if _, err := store.StartRun(ctx, run, 30); err != nil {
		t.Fatal(err)
	}
	var scope atomic.Pointer[records.HeldScope]
	none, _ := noHolds(ctx)
	scope.Store(&none)
	held := func(context.Context) (records.HeldScope, error) { return *scope.Load(), nil }

	// The holds module takes the lock exclusively while it places a hold.
	placing, err := pool.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer placing.Rollback(ctx) //nolint:errcheck // committed below
	if _, err := placing.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('chat.holds', 0))`); err != nil {
		t.Fatal(err)
	}
	type result struct{ forgot, kept int }
	done := make(chan result, 1)
	go func() {
		forgot, kept, err := store.ForgetRequester(ctx, ada, held)
		if err != nil {
			t.Error(err)
		}
		done <- result{forgot, kept}
	}()
	testdb.AwaitLockWait(t, pool, 1)
	scope.Store(&records.HeldScope{Channels: []uuid.UUID{channel}, Custodians: []uuid.UUID{}})
	if err := placing.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	r := <-done
	if r.forgot != 0 || r.kept != 1 {
		t.Errorf("forgot %d, kept %d; want the run the new hold covers kept", r.forgot, r.kept)
	}
	got, err := store.Run(ctx, run.ID)
	if err != nil || got.RequestedBy != ada {
		t.Errorf("the held run names %v, %v; want ada", got.RequestedBy, err)
	}
	_, _, err = store.ForgetRequester(ctx, ada, nil)
	if err == nil {
		t.Error("an erasure without an answer on holds")
	}
}
