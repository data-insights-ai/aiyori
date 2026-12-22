// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest/contract"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest/contract/oauthgrants"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the contracts the fake holds, as the app login: every
// query, constraint and grant they need.
func TestTheStoreHoldsTheStoreContracts(t *testing.T) {
	open := func(t *testing.T) contract.Store {
		pool, _ := testdb.New(t)
		return postgres.NewStore(pool, postgres.WithOutbox(outbox.NewWriter(outbox.Table(pool), nil)))
	}
	contract.Run(t, open)
	t.Run("oauth", func(t *testing.T) { oauthgrants.Run(t, open) })
}
