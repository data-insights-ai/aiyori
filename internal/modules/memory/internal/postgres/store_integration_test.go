// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// oldEntry is a proposed decision of a message written three days ago.
func oldEntry() memory.Entry {
	at := time.Now().UTC().Add(-72 * time.Hour).Truncate(time.Microsecond)
	return memory.Entry{ID: uuid.NewV7(), ChannelID: uuid.NewV7(), Kind: memory.KindDecision, State: memory.StateProposed, Text: "Ship it",
		MessageID: uuid.NewV7(), MessageAt: at, CreatedAt: at, UpdatedAt: at}
}

// raceLock is the advisory lock a test holds while the removal asks chat
// about holds, so an entry or summary written then lands in between.
const raceLock = 4711

// An entry written while the retention asks chat about holds, of a
// message chat was not asked about, stays for the next sweep.
func TestAnEntryWrittenWhileTheHoldsAreCheckedStays(t *testing.T) {
	pool, _ := testdb.New(t)
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	ctx := t.Context()
	if err := s.InsertEntry(ctx, oldEntry()); err != nil {
		t.Fatal(err)
	}
	held := func(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
		_, err := pool.Querier(ctx).Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, raceLock)
		return nil, err
	}
	service := memory.NewService(s, nil, nil, nil, memory.WithHolds(held))
	blocking, err := pool.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := blocking.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, raceLock); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	var n int
	go func() {
		var err error
		n, err = service.Expire(ctx, memory.Expiry{Before: time.Now()})
		done <- err
	}()
	testdb.AwaitLockWait(t, pool, 1)
	late := oldEntry()
	if err := s.InsertEntry(ctx, late); err != nil {
		t.Fatal(err)
	}
	if err := blocking.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil || n != 1 {
		t.Fatalf("expired %d, %v; want only the checked entry", n, err)
	}
	if _, err := s.Entry(ctx, late.ID); err != nil {
		t.Errorf("the entry written in between went: %v", err)
	}
}

// The query itself expires an entry no hold keeps whether keep comes as
// NULL or empty: a nil list never keeps every entry (over-retention).
func TestExpiryTakesANilOrEmptyKeep(t *testing.T) {
	pool, _ := testdb.New(t)
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	q := gen.New(pool.Pool())
	for name, keep := range map[string][]uuid.UUID{"nil": nil, "empty": {}} {
		e := oldEntry()
		if err := s.InsertEntry(t.Context(), e); err != nil {
			t.Fatal(err)
		}
		rows, err := q.ExpireEntries(t.Context(), gen.ExpireEntriesParams{
			Before: time.Now().Add(-time.Hour), InChannel: &e.ChannelID, Checked: []uuid.UUID{e.MessageID}, Keep: keep, RowLimit: 10,
		})
		if err != nil || len(rows) != 1 {
			t.Errorf("%s keep expired %d, %v", name, len(rows), err)
		}
	}
}
