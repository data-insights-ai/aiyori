// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
)

// The schema's functions run with pg_catalog as their search_path, so
// no object of the caller's can stand in for one they name, and only the
// app's login executes them, not PUBLIC, as chat.held.
func TestTheSchemasFunctionsAreClosed(t *testing.T) {
	pool, _ := testdb.New(t)
	rows, err := pool.Pool().Query(t.Context(), `
SELECT f.proname,
    coalesce('search_path=pg_catalog' = ANY(f.proconfig), false),
    EXISTS (SELECT 1 FROM aclexplode(coalesce(f.proacl, acldefault('f', f.proowner))) a WHERE a.grantee = 0)
FROM pg_proc f JOIN pg_namespace n ON n.oid = f.pronamespace
WHERE n.nspname = 'workflows'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := 0
	for rows.Next() {
		var name string
		var closedPath, public bool
		if err := rows.Scan(&name, &closedPath, &public); err != nil {
			t.Fatal(err)
		}
		found++
		if !closedPath || public {
			t.Errorf("%s: search_path pg_catalog %v, PUBLIC executes %v", name, closedPath, public)
		}
	}
	if err := rows.Err(); err != nil || found == 0 {
		t.Fatalf("functions found %d: %v", found, err)
	}
}
