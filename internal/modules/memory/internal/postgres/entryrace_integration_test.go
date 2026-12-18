// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Two deliveries of one closed poll insert its decision's fixed id at
// once: the one that waits on the other's commit gets ErrConflict, which
// is tried again and then finds the decision, never a second one.
func TestAnEntryOfOneIDInsertedTwiceAtOnceIsAConflict(t *testing.T) {
	pool, _ := testdb.New(t)
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	ctx := t.Context()
	e := oldEntry()
	inserted, release := make(chan struct{}), make(chan struct{})
	first := make(chan error, 1)
	go func() {
		first <- s.InTx(ctx, func(ctx context.Context, tx memory.Store) error {
			if err := tx.InsertEntry(ctx, e); err != nil {
				return err
			}
			close(inserted)
			<-release
			return nil
		})
	}()
	<-inserted
	second := make(chan error, 1)
	go func() {
		second <- s.InTx(ctx, func(ctx context.Context, tx memory.Store) error { return tx.InsertEntry(ctx, e) })
	}()
	testdb.AwaitLockWait(t, pool, 1)
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if err := <-second; !errors.Is(err, memory.ErrConflict) {
		t.Errorf("the second insert: %v, want a conflict", err)
	}
}
