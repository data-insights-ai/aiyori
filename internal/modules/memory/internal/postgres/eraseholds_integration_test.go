// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// A hold that commits while an erasure waits for the holds lock keeps the
// names on the entries of the messages it covers: the erasure asks chat
// only once it has the lock, in the transaction that forgets.
func TestAHoldPlacedWhileAnErasureWaitsKeepsTheNames(t *testing.T) {
	pool, _ := testdb.New(t)
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	ctx := context.Background()
	ada := uuid.NewV7()
	e := oldEntry()
	e.ProposedBy = ada
	if err := s.InsertEntry(ctx, e); err != nil {
		t.Fatal(err)
	}
	var covered atomic.Pointer[[]uuid.UUID]
	covered.Store(&[]uuid.UUID{})
	held := func(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
		var keep []uuid.UUID
		for _, id := range ids {
			if slices.Contains(*covered.Load(), id) {
				keep = append(keep, id)
			}
		}
		return keep, nil
	}
	service := memory.NewService(s, nil, nil, nil, memory.WithHolds(memorytest.HeldMessages(held)))

	// The holds module takes the lock exclusively while it places a hold.
	placing, err := pool.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer placing.Rollback(ctx) //nolint:errcheck // committed below
	if _, err := placing.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('chat.holds', 0))`); err != nil {
		t.Fatal(err)
	}
	type result struct {
		kept int
		err  error
	}
	done := make(chan result, 1)
	go func() {
		kept, err := service.ErasePerson(ctx, ada)
		done <- result{kept, err}
	}()
	testdb.AwaitLockWait(t, pool, 1)
	covered.Store(&[]uuid.UUID{e.MessageID})
	if err := placing.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	r := <-done
	if r.err != nil || r.kept != 1 {
		t.Errorf("the erasure kept %d, %v; want the entry the new hold covers", r.kept, r.err)
	}
	got, err := s.Entry(ctx, e.ID)
	if err != nil || got.ProposedBy != ada {
		t.Errorf("the held entry names %v, %v; want ada", got.ProposedBy, err)
	}
}
