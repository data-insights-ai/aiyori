// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"bytes"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// queue is a store with n deliveries due at now for one webhook.
func queue(t *testing.T, n int, now time.Time) *postgres.Store {
	t.Helper()
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	hook := integrations.Integration{
		ID: uuid.NewV7(), Kind: integrations.KindOutgoing, Name: "CI", ChannelID: uuid.NewV7(), AccountID: uuid.NewV7(),
		URL: "https://ci.example.org/", SecretSalt: bytes.Repeat([]byte{1}, 16), CreatedBy: uuid.NewV7(), CreatedAt: now,
	}
	if err := store.InsertIntegration(t.Context(), hook); err != nil {
		t.Fatal(err)
	}
	for range n {
		d := integrations.Delivery{
			ID: uuid.NewV7(), IntegrationID: hook.ID, ChannelID: hook.ChannelID, MessageID: uuid.NewV7(),
			Status: egress.DeliveryPending, NextAttemptAt: &now, CreatedAt: now, UpdatedAt: now,
		}
		if _, err := store.InsertDelivery(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

// work claims one delivery at a time until none is due and records each.
func work(t *testing.T, store *postgres.Store, now time.Time, claimed func(integrations.Delivery)) {
	for {
		due, err := store.ClaimDue(t.Context(), now, now.Add(time.Minute), 1, nil)
		if err != nil {
			t.Error(err)
			return
		}
		if len(due) == 0 {
			return
		}
		claimed(due[0])
	}
}

// Two workers claiming at once take every due delivery exactly once
// (SKIP LOCKED), and each claim counts an attempt.
func TestTwoWorkersClaimEachDeliveryOnce(t *testing.T) {
	const total = 40
	now := time.Now().UTC().Truncate(time.Microsecond)
	store := queue(t, total, now)
	var mu sync.Mutex
	claims := map[uuid.UUID][]int{}
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			work(t, store, now, func(d integrations.Delivery) {
				mu.Lock()
				defer mu.Unlock()
				claims[d.ID] = append(claims[d.ID], d.Attempts)
			})
		})
	}
	wg.Wait()
	if len(claims) != total {
		t.Errorf("claimed %d of %d", len(claims), total)
	}
	for id, attempts := range claims {
		if len(attempts) != 1 || attempts[0] != 1 {
			t.Errorf("%s: claims with attempts %v", id, attempts)
		}
	}
}
