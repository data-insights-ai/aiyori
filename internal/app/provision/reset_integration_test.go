// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package provision_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/provision"
)

// A reset, as the administrator, drops the instance's database while an
// autovacuum worker and a session of the instance's own app login are in
// it: DROP DATABASE … WITH (FORCE) would need pg_signal_backend for the
// worker. A session of another role keeps the database, which stays open
// to the instance.
func TestAResetEndsAutovacuumAndTheInstancesSessions(t *testing.T) {
	server := platformServer(t)
	super := conn(t, server)
	suffix := random(t)
	admin, a := "provisioner_"+suffix, "acme"+suffix
	exec(t, super, "CREATE ROLE "+admin+" LOGIN CREATEDB CREATEROLE")
	t.Cleanup(func() { cleanup(t, admin, a) })
	if err := platform(t, server, super, admin); err != nil {
		t.Fatalf("platform: %v", err)
	}
	asAdmin := conn(t, server+" user="+admin+" dbname=postgres")
	connectAs := func(ctx context.Context, database string) (*pgx.Conn, error) {
		return pgx.Connect(ctx, server+" user="+admin+" dbname="+database)
	}
	if err := provision.Instance(t.Context(), asAdmin, a, connectAs); err != nil {
		t.Fatalf("provision: %v", err)
	}
	// A table whose vacuum sleeps after every page holds the worker that
	// comes for its dead rows (postgres-platform: autovacuum_naptime=1).
	inA, err := pgx.Connect(t.Context(), server+" dbname="+a)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, inA, `CREATE TABLE slow (n int) WITH (autovacuum_vacuum_threshold = 0, autovacuum_vacuum_scale_factor = 0,
  autovacuum_vacuum_cost_delay = 100, autovacuum_vacuum_cost_limit = 1)`)
	exec(t, inA, "INSERT INTO slow SELECT generate_series(1, 200000)")
	exec(t, inA, "DELETE FROM slow")
	_ = inA.Close(t.Context())
	exec(t, super, `DO $$ BEGIN
  FOR i IN 1..300 LOOP
    EXIT WHEN EXISTS (SELECT FROM pg_stat_activity WHERE datname = '`+a+`' AND backend_type = 'autovacuum worker');
    PERFORM pg_sleep(0.1);
    PERFORM pg_stat_clear_snapshot();
  END LOOP;
  IF NOT EXISTS (SELECT FROM pg_stat_activity WHERE datname = '`+a+`' AND backend_type = 'autovacuum worker') THEN
    RAISE 'no autovacuum worker came to `+a+`';
  END IF;
END $$`)
	app := conn(t, server+" dbname="+a+" user="+provision.Login(a, "app"))
	if err := provision.Reset(t.Context(), asAdmin, a); err != nil {
		t.Fatalf("reset with autovacuum and the app's session: %v", pgDetail(err))
	}
	if err := app.Ping(t.Context()); err == nil {
		t.Error("the app's session outlived the reset")
	}

	if err := provision.Instance(t.Context(), asAdmin, a, connectAs); err != nil {
		t.Fatalf("provision after the reset: %v", err)
	}
	conn(t, server+" dbname="+a)
	err = provision.Reset(t.Context(), asAdmin, a)
	if err == nil || !strings.Contains(err.Error(), "being accessed by other users") {
		t.Errorf("reset with another role's session: %v", err)
	}
	conn(t, server+" dbname="+a+" user="+provision.Login(a, "app"))
}
