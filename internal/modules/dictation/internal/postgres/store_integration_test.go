// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation/dictationtest"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the fake's contract against the real schema, as the app
// login.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	dictationtest.StoreContract(t, func(t *testing.T) dictation.Store {
		pool, _ := testdb.New(t)
		return postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	})
}

// Each save wakes the relay once it committed.
func TestASaveWakesTheRelay(t *testing.T) {
	pool, _ := testdb.New(t)
	woken := 0
	s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() { woken++ }))
	for range 2 {
		if err := s.Save(t.Context(), dictation.Config{Mode: dictation.ModeOff}); err != nil {
			t.Fatal(err)
		}
	}
	if woken != 2 {
		t.Errorf("woken %d", woken)
	}
}
