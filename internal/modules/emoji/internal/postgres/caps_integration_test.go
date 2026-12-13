// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// An insert waits for one under way and counts what it stored: two adds
// at once stay within a cap.
func TestAnInsertCountsTheOneUnderWay(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	ctx := context.Background()
	ada, at := uuid.NewV7(), time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	// The first insert holds the lock as Insert does and commits only once
	// the second waits on it.
	first, err := pool.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Rollback(ctx) //nolint:errcheck // committed below
	if _, err := first.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('emoji.custom_emoji', 0))`); err != nil {
		t.Fatal(err)
	}
	_, err = first.Exec(ctx, `INSERT INTO emoji.custom_emoji (id, name, content_type, animated, created_by, created_at)
		VALUES ($1, 'one', 'image/png', false, $2, $3)`,
		uuid.NewV7(), ada, at)
	if err != nil {
		t.Fatal(err)
	}
	full := errors.New("full")
	second := make(chan error, 1)
	go func() {
		e := emoji.CustomEmoji{ID: uuid.NewV7(), Name: "two", ContentType: "image/png", CreatedBy: ada, CreatedAt: at}
		second <- store.Insert(ctx, e, func(_, byCreator int) error {
			if byCreator >= 1 {
				return full
			}
			return nil
		})
	}()
	testdb.AwaitLockWait(t, pool, 1)
	if err := first.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-second; !errors.Is(err, full) {
		t.Errorf("the second insert: %v, want the cap's refusal", err)
	}
}
