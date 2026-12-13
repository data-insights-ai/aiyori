// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The store holds the fake's contract against its schema, as the app
// login, beside the built-in servers its migrations add; what it wrote is
// read from the outbox, and the relay is woken after every commit that
// wrote to it (once per entry: the relay takes many wakes as one).
func TestTheStoreHoldsTheStoreContract(t *testing.T) {
	connectorstest.StoreContract(t, func(t *testing.T) (connectors.Store, connectorstest.Written) {
		pool, _ := testdb.New(t)
		woken := 0
		s := postgres.NewConnectors(pool, outbox.NewWriter(outbox.Table(pool), func() { woken++ }))
		return s, func() (int, []uuid.UUID) {
			ctx := t.Context()
			var events, entries, commits int
			err := pool.Pool().QueryRow(ctx, `SELECT count(*) FILTER (WHERE message_type <> $1), count(*), count(DISTINCT xmin::text)
				FROM outbox.outbox_entries`, connectors.Removed).Scan(&events, &entries, &commits)
			if err != nil {
				t.Fatal(err)
			}
			if woken != entries || (commits == 0) != (woken == 0) {
				t.Errorf("woken %d times for %d entries in %d commits", woken, entries, commits)
			}
			rows, err := pool.Pool().Query(ctx, `SELECT (payload->>'connectorId')::uuid FROM outbox.outbox_entries WHERE message_type = $1`, connectors.Removed)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var removed []uuid.UUID
			for rows.Next() {
				var id uuid.UUID
				if err := rows.Scan(&id); err != nil {
					t.Fatal(err)
				}
				removed = append(removed, id)
			}
			return events, removed
		}
	})
}
