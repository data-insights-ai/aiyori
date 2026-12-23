// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the fake's contract against the real schema, as the app
// login.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	documentstest.StoreContract(t, func(t *testing.T) documents.Store {
		pool, _ := testdb.New(t)
		return postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	})
}
