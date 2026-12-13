// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/encryptiontest"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the fake's contract against its schema, as the app
// login.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	encryptiontest.StoreContract(t, func(t *testing.T) encryptiontest.Stores {
		pool, _ := testdb.New(t)
		return postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	})
}
