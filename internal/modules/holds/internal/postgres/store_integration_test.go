// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/members"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// queued records the exports whose job was inserted, in the transaction.
type queued struct{ ids []uuid.UUID }

func (q *queued) EnqueueTx(_ context.Context, _ pgx.Tx, id uuid.UUID) error {
	q.ids = append(q.ids, id)
	return nil
}

func stores(t *testing.T) (*pgxbackend.Pool, *postgres.Store, *postgres.Exports, *queued) {
	pool, _ := testdb.New(t)
	events := outbox.NewWriter(outbox.Table(pool), nil)
	q := &queued{}
	return pool, postgres.NewStore(pool, events), postgres.NewExports(pool, events, q), q
}

func aHold(now time.Time) holds.Hold {
	return holds.Hold{
		ID: uuid.NewV7(), Matter: "Acme", Description: "d", From: now.Add(-time.Hour), CreatedBy: uuid.NewV7(), CreatedAt: now, UpdatedAt: now, Version: 1,
		Custodians: []holds.Custodian{{PersonID: uuid.NewV7(), Name: "Ada", Email: "ada@example.org"}}, Channels: []uuid.UUID{uuid.NewV7()},
	}
}

// A change of the holds takes chat's holds lock exclusively: it waits for
// a removal that holds it shared, so the removal finishes on the holds it
// read.
func TestAChangeOfTheHoldsWaitsForARemovalInFlight(t *testing.T) {
	pool, s, _, _ := stores(t)
	ctx := t.Context()
	removal, err := pool.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = removal.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := removal.Exec(ctx, "SELECT pg_advisory_xact_lock_shared(hashtextextended('chat.holds', 0))"); err != nil {
		t.Fatal(err)
	}
	changed := make(chan error, 1)
	go func() {
		changed <- s.InTx(ctx, func(ctx context.Context, tx holds.Store) error {
			if err := tx.LockHolds(ctx); err != nil {
				return err
			}
			return tx.InsertHold(ctx, aHold(time.Now()))
		})
	}()
	testdb.AwaitLockWait(t, pool, 1)
	select {
	case err := <-changed:
		t.Fatalf("the change did not wait: %v", err)
	default:
	}
	if err := removal.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-changed; err != nil {
		t.Fatal(err)
	}
}

// No hold in force drops every kept change, whether keep comes as NULL
// or empty, through the store and through the query itself: a nil list
// never keeps them all (over-retention of personal data).
func TestDroppingTakesANilOrEmptyKeep(t *testing.T) {
	pool, _, _, _ := stores(t)
	m := postgres.NewMembers(pool)
	ctx := t.Context()
	save := func() {
		t.Helper()
		err := m.SaveChanges(ctx, []members.Change{{ID: uuid.NewV7().String(), ChannelID: uuid.NewV7(), UserID: uuid.NewV7(), Added: true, At: time.Now()}})
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, keep := range map[string][]uuid.UUID{"nil": nil, "empty": {}} {
		save()
		if n, err := m.DropExcept(ctx, keep); err != nil || n != 1 {
			t.Errorf("the store with a %s keep dropped %d, %v", name, n, err)
		}
		save()
		if n, err := gen.New(pool.Pool()).DropMemberChangesExcept(ctx, keep); err != nil || n != 1 {
			t.Errorf("the query with a %s keep dropped %d, %v", name, n, err)
		}
	}
}
