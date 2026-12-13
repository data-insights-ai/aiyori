// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package testdb_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
)

func TestTheTestDatabaseConnectsAsTheAppLogin(t *testing.T) {
	pool, _ := testdb.New(t)
	var user string
	if err := pool.Pool().QueryRow(t.Context(), "SELECT current_user").Scan(&user); err != nil {
		t.Fatal(err)
	}
	if user != "aiyori_app" {
		t.Errorf("connected as %s, want aiyori_app", user)
	}
	if _, err := pool.Pool().Exec(t.Context(), "CREATE TABLE public.intruder (id int)"); err == nil {
		t.Error("the app login created a table in public")
	}
}
