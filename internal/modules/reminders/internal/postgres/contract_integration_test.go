// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the fake's contract against its schema, as the app
// login, with the database's clock.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	reminderstest.StoreContract(t, func(t *testing.T) reminders.Store {
		pool, _ := testdb.New(t)
		return postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	})
}
