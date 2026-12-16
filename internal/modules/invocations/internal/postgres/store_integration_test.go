// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

// The store holds the contract the fake holds, as the app login: every
// query, constraint and grant it needs.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	invocationstest.StoreContract(t, func(t *testing.T) invocations.Store {
		pool, _ := testdb.New(t)
		return postgres.NewStore(pool)
	})
}

// The work role's store holds what it does as the work login, on what the
// api's wrote.
func TestTheWorkStoreHoldsTheWorkContract(t *testing.T) {
	invocationstest.WorkContract(t, func(t *testing.T) (invocations.Store, invocations.Store) {
		pool, name := testdb.New(t)
		return postgres.NewStore(pool), postgres.NewStore(testdb.Pool(t, name, "aiyori_work"))
	})
}
