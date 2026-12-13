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
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/deliverytest"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the fake's contract against its schema, as the app
// login.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	deliverytest.StoreContract(t, func(t *testing.T) delivery.Store {
		pool, _ := testdb.New(t)
		return postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	})
}

// An event wakes the relay once its transaction committed.
func TestAnEventWakesTheRelay(t *testing.T) {
	pool, _ := testdb.New(t)
	woken := 0
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() { woken++ }))
	ada := uuid.NewV7()
	err := s.InTx(t.Context(), func(ctx context.Context, tx delivery.Store) error {
		if _, err := tx.LockChoice(ctx, ada, time.Now()); err != nil {
			return err
		}
		return tx.Emit(ctx, notify.Event{Type: notify.SettingsChanged, Topic: notify.UserTopic(ada)})
	})
	if err != nil || woken != 1 {
		t.Errorf("%v, woken %d", err, woken)
	}
}
