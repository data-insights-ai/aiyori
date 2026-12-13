// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/holdstest"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/members"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/postgres"
)

// The stores hold the fakes' contracts against their schema, as the app
// login.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	holdstest.StoreContract(t, func(t *testing.T) holds.Store {
		_, s, _, _ := stores(t)
		return s
	})
}

func TestTheStoreHoldsTheExportsContract(t *testing.T) {
	holdstest.ExportsContract(t, func(t *testing.T) (export.Store, holds.Store) {
		_, s, x, _ := stores(t)
		return x, s
	})
}

func TestTheStoreHoldsTheMembersContract(t *testing.T) {
	holdstest.MembersContract(t, func(t *testing.T) members.Store {
		pool, _, _, _ := stores(t)
		return postgres.NewMembers(pool)
	})
}
