// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/meetingstest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the fake's contract against its schema, as the app
// login.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	meetingstest.StoreContract(t, func(t *testing.T) meetings.Store {
		pool, _ := testdb.New(t)
		return postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	})
}
