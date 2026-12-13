// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"strings"
	"testing"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/groupstest"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the fake's contract against its schema, as the app
// login, with the accounts and providers its foreign keys name.
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	groupstest.StoreContract(t, func(t *testing.T) (groups.Store, groupstest.Rows) {
		pool, _ := testdb.New(t)
		s := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
		return s, groupstest.Rows{Account: func() uuid.UUID { return account(t, pool) }, Provider: func() uuid.UUID { return signOnProvider(t, pool) }}
	})
}

// account stores a person's account, which a group's rows reference.
func account(t *testing.T, pool *pgxbackend.Pool) uuid.UUID {
	t.Helper()
	id := uuid.NewV7()
	if _, err := pool.Pool().Exec(t.Context(), `INSERT INTO identity.users (id, kind, email, display_name, role, webauthn_handle, created_at)
			VALUES ($1, 'person', $2, 'P', 'member', $3, now())`,
		id, id.String()+"@example.org", []byte(strings.ReplaceAll(id.String(), "-", ""))); err != nil {
		t.Fatal(err)
	}
	return id
}

// signOnProvider stores an OIDC provider, which a managed group names.
func signOnProvider(t *testing.T, pool *pgxbackend.Pool) uuid.UUID {
	t.Helper()
	id := uuid.NewV7()
	if _, err := pool.Pool().Exec(t.Context(), `INSERT INTO identity.sign_on_providers (id, name, issuer, client_id, created_at, updated_at)
		VALUES ($1, 'Okta', $2, 'aiyori', now(), now())`, id, "https://"+id.String()+".example"); err != nil {
		t.Fatal(err)
	}
	return id
}
