// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

const definition = `{"trigger":{"kind":"member"},"steps":[{"id":"a","kind":"wait","minutes":1}]}`

func open(t *testing.T) (*pgxbackend.Pool, *postgres.Store) {
	t.Helper()
	pool, _ := testdb.New(t)
	return pool, postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}), &workflowstest.Queue{}, &audittest.Recorder{})
}

func workflow(channel uuid.UUID, name string) workflows.Workflow {
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	return workflows.Workflow{
		ID: uuid.NewV7(), Scope: workflows.ScopeChannel, ChannelID: channel, OwnerID: uuid.NewV7(), Name: name, Enabled: true,
		Version: 1, Definition: []byte(definition), CreatedAt: at, UpdatedAt: at,
	}
}

// hold begins a transaction the test commits or rolls back itself.
func hold(t *testing.T, pool *pgxbackend.Pool) pgx.Tx {
	t.Helper()
	tx, err := pool.Pool().Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	return tx
}

// Two workflows added to a channel at once cannot pass its limit: an
// insert that holds the channel's lock with the last free place makes the
// other wait, which then counts it and is refused.
func TestAddingAtOnceKeepsTheChannelsLimit(t *testing.T) {
	pool, store := open(t)
	ctx := context.Background()
	channel := uuid.NewV7()
	if err := store.Insert(ctx, workflow(channel, "First"), 2, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	other := hold(t, pool)
	second := workflow(channel, "Second")
	if _, err := other.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('workflows:' || $1::uuid::text, 0))", channel); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Exec(ctx, `INSERT INTO workflows.workflows (id, scope, channel_id, owner_id, name, enabled, version, created_at, updated_at)
		VALUES ($1, 'channel', $2, $3, $4, true, 1, now(), now())`, second.ID, channel, second.OwnerID, second.Name); err != nil {
		t.Fatal(err)
	}
	var done sync.WaitGroup
	var added error
	done.Go(func() { added = store.Insert(ctx, workflow(channel, "Third"), 2, workflows.Event{}) })
	testdb.AwaitLockWait(t, pool, 1)
	if err := other.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	done.Wait()
	if !errors.Is(added, workflows.ErrConflict) {
		t.Errorf("a third workflow while the second was being added: %v; want the limit's conflict", added)
	}
}

// A change computed from a state that another transaction is replacing
// waits for it under the row's lock and is then refused, instead of
// writing the state it read back over the other change.
func TestAChangeWaitsForTheOneBeforeAndIsRefused(t *testing.T) {
	pool, store := open(t)
	ctx := context.Background()
	w := workflow(uuid.NewV7(), "Standup")
	if err := store.Insert(ctx, w, 50, workflows.Event{}); err != nil {
		t.Fatal(err)
	}
	disabling := hold(t, pool)
	if _, err := disabling.Exec(ctx, "UPDATE workflows.workflows SET enabled = false WHERE id = $1", w.ID); err != nil {
		t.Fatal(err)
	}
	renamed := w
	renamed.Name = "Daily"
	var done sync.WaitGroup
	var changed error
	done.Go(func() {
		changed = store.Update(ctx, renamed, w, false, w.OwnerID, workflows.Event{ChannelID: w.ChannelID, WorkflowID: w.ID})
	})
	testdb.AwaitLockWait(t, pool, 1)
	if err := disabling.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	done.Wait()
	if !errors.Is(changed, workflows.ErrConflict) {
		t.Fatalf("a rename computed before the disable: %v; want a conflict", changed)
	}
	got, err := store.Workflow(ctx, w.ID)
	if err != nil || got.Enabled || got.Name != "Standup" {
		t.Errorf("after both: %+v %v; want disabled and not renamed", got, err)
	}
}
