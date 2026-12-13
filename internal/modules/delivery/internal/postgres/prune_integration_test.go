// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// A subscription renewed while the prune waits on its row is kept: the
// prune checks its renewal again once the renewal committed.
func TestThePruneKeepsASubscriptionRenewedMeanwhile(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	ctx := context.Background()
	old := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	sub := delivery.Subscription{
		ID: uuid.NewV7(), UserID: uuid.NewV7(), Endpoint: "https://push.example/1", P256dh: []byte{1}, Auth: []byte{2}, CreatedAt: old, RenewedAt: old,
	}
	if _, err := store.SavePushSubscription(ctx, sub, 10); err != nil {
		t.Fatal(err)
	}

	// The renewal holds the row and commits only once the prune waits on it.
	renewal, err := pool.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer renewal.Rollback(ctx) //nolint:errcheck // committed below
	if _, err := renewal.Exec(ctx, `UPDATE delivery.push_subscriptions SET renewed_at = $2 WHERE id = $1`, sub.ID, old.AddDate(1, 0, 0)); err != nil {
		t.Fatal(err)
	}
	pruned := make(chan int, 1)
	go func() {
		n, err := store.PrunePushSubscriptions(ctx, old.Add(time.Hour), 10)
		if err != nil {
			t.Error(err)
		}
		pruned <- n
	}()
	testdb.AwaitLockWait(t, pool, 1)
	if err := renewal.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n := <-pruned; n != 0 {
		t.Errorf("the prune deleted %d subscriptions renewed meanwhile", n)
	}
	if subs, err := store.PushSubscriptionsOf(ctx, sub.UserID); err != nil || len(subs) != 1 {
		t.Errorf("the renewed subscription: %v, %v", subs, err)
	}
}
