// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package idempotency_test

import (
	"log/slog"
	"net/http"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/idempotency"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
)

// The api's login keeps, replays and sweeps keys in the migrated table.
func TestTheStoreKeepsAnswersInTheDatabase(t *testing.T) {
	pool, _ := testdb.New(t)
	store := idempotency.NewStore(pool.Pool(), nil)
	var calls int
	h := idempotency.Middleware(store, ada, slog.New(slog.DiscardHandler))(counted(http.StatusCreated, &calls))
	first, again := post(t, h, "k", "{}"), post(t, h, "k", "{}")
	if calls != 1 || first.Code != http.StatusCreated || again.Code != http.StatusCreated {
		t.Fatalf("%d calls, %d then %d", calls, first.Code, again.Code)
	}
	if _, err := store.DeleteExpired(t.Context()); err != nil {
		t.Fatal(err)
	}
}
