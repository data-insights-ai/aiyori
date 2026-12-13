// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji/emojitest"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the fake's contract against the real schema, as the app
// login, and wakes the relay after each change.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	emojitest.StoreContract(t, func(t *testing.T) (emoji.Store, func() int) {
		pool, _ := testdb.New(t)
		woken := 0
		s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() { woken++ }))
		return s, func() int {
			var n int
			err := pool.Pool().QueryRow(t.Context(), `SELECT count(*) FROM outbox.outbox_entries WHERE message_type = $1`, string(emoji.EventChanged)).Scan(&n)
			if err != nil {
				t.Fatal(err)
			}
			if woken != n {
				t.Errorf("woken %d times for %d events", woken, n)
			}
			return n
		}
	})
}
