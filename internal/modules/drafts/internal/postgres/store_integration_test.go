// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/draftstest"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the contract the fake holds, as the app login: every
// query, constraint and grant it needs.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	draftstest.StoreContract(t, func(t *testing.T) drafts.Store {
		pool, _ := testdb.New(t)
		return postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	})
}
