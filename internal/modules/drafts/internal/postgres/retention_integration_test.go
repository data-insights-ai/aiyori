// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// A draft saved while the retention sweep waits on its row is kept: the
// sweep checks its age again once the save committed.
func TestTheRetentionKeepsADraftSavedDuringTheSweep(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	ctx := context.Background()
	old := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	draft := drafts.Draft{ID: uuid.NewV7(), UserID: uuid.NewV7(), ChannelID: uuid.NewV7(), Markdown: "old", UpdatedAt: old}
	d, err := store.SaveDraft(ctx, draft)
	if err != nil {
		t.Fatal(err)
	}

	// The save holds the row and commits only once the sweep waits on it.
	save, err := pool.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer save.Rollback(ctx) //nolint:errcheck // committed below
	if _, err := save.Exec(ctx, `UPDATE drafts.drafts SET updated_at = $2 WHERE id = $1`, d.ID, old.AddDate(1, 0, 0)); err != nil {
		t.Fatal(err)
	}
	swept := make(chan []drafts.Event, 1)
	go func() {
		gone, err := store.DeleteDraftsBefore(ctx, old.Add(time.Hour), 10)
		if err != nil {
			t.Error(err)
		}
		swept <- gone
	}()
	testdb.AwaitLockWait(t, pool, 1)
	if err := save.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if gone := <-swept; len(gone) != 0 {
		t.Errorf("the sweep deleted a draft saved meanwhile: %+v", gone)
	}
	if _, err := store.DraftAt(ctx, d.UserID, d.Place); err != nil {
		t.Errorf("the saved draft: %v", err)
	}
}
