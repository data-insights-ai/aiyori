// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package provision_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	osexec "os/exec"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/app/migrations"
	"github.com/data-insights-ai/aiyori/internal/app/provision"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
)

// Two instances on one cluster, provisioned by an administrator who is no
// superuser: each migrates as its own migrate login, serves as its own
// app login with the rights of aiyori_app, and cannot reach the other's
// database. Provisioning again changes nothing.
func TestInstancesShareAClusterButNotTheirDatabases(t *testing.T) {
	ctx := t.Context()
	suffix := random(t)
	admin := "provisioner_" + suffix
	server := platformServer(t)
	super := conn(t, server)
	exec(t, super, "CREATE ROLE "+admin+" LOGIN CREATEDB CREATEROLE")
	a, b := "acme"+suffix, "bolt"+suffix
	t.Cleanup(func() { cleanup(t, admin, a, b) })

	connectAs := func(user string) func(context.Context, string) (*pgx.Conn, error) {
		return func(ctx context.Context, database string) (*pgx.Conn, error) {
			return pgx.Connect(ctx, server+" user="+user+" dbname="+database)
		}
	}
	if err := provision.Platform(ctx, super, admin, connectAs("postgres")); err != nil {
		t.Fatalf("platform: %v", err)
	}
	var monitors bool
	err := super.QueryRow(ctx, "SELECT pg_has_role($1, 'pg_monitor', 'MEMBER')", provision.Monitor).Scan(&monitors)
	if err != nil || !monitors {
		t.Errorf("the platform's monitor login takes pg_monitor: %v, %v", monitors, err)
	}
	asAdmin := conn(t, server+" user="+admin+" dbname=postgres")
	for _, instance := range []string{a, b, a} {
		if err := provision.Instance(ctx, asAdmin, instance, connectAs(admin)); err != nil {
			t.Fatalf("provision %s: %v", instance, err)
		}
	}
	err = migrations.Up(ctx, server+" dbname="+a+" user="+provision.Login(a, "migrate"), false, func(string, int) {})
	if err != nil {
		t.Fatalf("migrate %s: %v", a, pgDetail(err))
	}

	app := conn(t, server+" dbname="+a+" user="+provision.Login(a, "app"))
	var current string
	err = app.QueryRow(ctx, "SELECT current_user FROM (SELECT count(*) FROM identity.users) AS n").Scan(&current)
	if err != nil || current != "aiyori_app" {
		t.Errorf("the app login reads identity.users as %q, %v; want aiyori_app", current, err)
	}
	if _, err := pgx.Connect(ctx, server+" dbname="+a+" user="+provision.Login(b, "app")); err == nil {
		t.Errorf("%s connected to %s", provision.Login(b, "app"), a)
	}
	if _, err := pgx.Connect(ctx, server+" dbname="+a+" user="+provision.Group("app")); err == nil {
		t.Errorf("the group aiyori_app connected to %s", a)
	}
	var distance float64
	err = app.QueryRow(ctx, "SELECT '[1,2]'::pgvector.vector OPERATOR(pgvector.<->) '[1,3]'::pgvector.vector").Scan(&distance)
	if err != nil || distance != 1 {
		t.Errorf("pgvector in %s: %v, %v; want 1", a, distance, err)
	}
}

// Provisioning never takes over a role or database of an instance's names
// that is not the instance's own: a role another made, a login squatted
// in another instance's role, an instance's login added to another's
// role, a database of another owner. Each is refused before anything
// changes.
func TestProvisioningRefusesWhatIsNotTheInstancesOwn(t *testing.T) {
	ctx := t.Context()
	suffix := random(t)
	admin := "provisioner_" + suffix
	server := platformServer(t)
	super := conn(t, server)
	exec(t, super, "CREATE ROLE "+admin+" LOGIN CREATEDB CREATEROLE")
	a, foe, squat, owned := "acme"+suffix, "foe"+suffix, "squat"+suffix, "owned"+suffix
	t.Cleanup(func() { cleanup(t, admin, a, foe, squat, owned) })
	connectAs := func(ctx context.Context, database string) (*pgx.Conn, error) {
		return pgx.Connect(ctx, server+" user="+admin+" dbname="+database)
	}
	if err := provision.Platform(ctx, super, admin, func(ctx context.Context, database string) (*pgx.Conn, error) {
		return pgx.Connect(ctx, server+" user=postgres dbname="+database)
	}); err != nil {
		t.Fatalf("platform: %v", err)
	}
	asAdmin := conn(t, server+" user="+admin+" dbname=postgres")
	if err := provision.Instance(ctx, asAdmin, a, connectAs); err != nil {
		t.Fatalf("provision %s: %v", a, err)
	}
	exec(t, super, "CREATE ROLE "+foe+" LOGIN")
	exec(t, super, "CREATE ROLE "+provision.Login(squat, "app")+" LOGIN IN ROLE "+a)
	exec(t, super, "CREATE ROLE "+owned+" NOLOGIN")
	exec(t, super, "CREATE DATABASE "+owned+" OWNER "+admin)
	for _, instance := range []string{foe, squat, owned} {
		err := provision.Instance(ctx, asAdmin, instance, connectAs)
		if err == nil || !strings.Contains(err.Error(), "not the instance's own") {
			t.Errorf("provision %s over what is not its own: %v", instance, err)
		}
	}
	if err := provision.Instance(ctx, asAdmin, a, connectAs); err == nil || !strings.Contains(err.Error(), "not the instance's own") {
		t.Errorf("provision %s again with another's login in its role: %v", a, err)
	}
}

// platformDSN is the cluster of dev/test-services.yaml's postgres-platform;
// TEST_POSTGRES_PLATFORM overrides it.
func platformDSN() string {
	if dsn := os.Getenv("TEST_POSTGRES_PLATFORM"); dsn != "" {
		return dsn
	}
	return "host=127.0.0.1 port=55471 user=postgres sslmode=disable"
}

// platformServer is platformDSN once it is known to be another cluster
// than testdb's: Platform makes aiyori_migrate and its kin groups that
// cannot log in, and roles belong to the whole cluster, while the other
// packages' test databases (internal/app/testdb) log in with roles of
// those names, which their init.sql keeps as it finds them. A cluster is
// known by its system identifier; testdb's cluster when it is down is
// none to protect.
func platformServer(t *testing.T) string {
	t.Helper()
	dsn := platformDSN()
	platform, err := systemIdentifier(t.Context(), dsn)
	if err != nil {
		t.Fatalf("connect to the platform's test PostgreSQL (TEST_POSTGRES_PLATFORM, "+
			"postgres-platform of dev/test-services.yaml: make test-services-up): %v", err)
	}
	if shared, err := systemIdentifier(t.Context(), testdb.Server()); err == nil && shared == platform {
		t.Fatal("TEST_POSTGRES_PLATFORM is the cluster of TEST_POSTGRES; the provision tests need a cluster of their own")
	}
	return dsn
}

func systemIdentifier(ctx context.Context, dsn string) (int64, error) {
	c, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return 0, err
	}
	defer func() { _ = c.Close(context.Background()) }()
	var id int64
	err = c.QueryRow(ctx, "SELECT system_identifier FROM pg_control_system()").Scan(&id)
	return id, err
}

func conn(t *testing.T, dsn string) *pgx.Conn {
	t.Helper()
	c, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatalf("connect to the test PostgreSQL (make test-services-up): %v", err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}

func exec(t *testing.T, c *pgx.Conn, sql string) {
	t.Helper()
	if _, err := c.Exec(t.Context(), sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// cleanup drops what the test made; the cluster's groups and template
// stay, as on a platform.
func cleanup(t *testing.T, admin string, instances ...string) {
	t.Helper()
	ctx := context.Background()
	c, err := pgx.Connect(ctx, platformDSN())
	if err != nil {
		return
	}
	defer func() { _ = c.Close(ctx) }()
	for _, i := range instances {
		_, _ = c.Exec(ctx, "DROP DATABASE IF EXISTS "+i+" WITH (FORCE)")
		for _, l := range []string{"migrate", "app", "work", "audit_retention", "monitor"} {
			_, _ = c.Exec(ctx, "DROP ROLE IF EXISTS "+provision.Login(i, l))
		}
		_, _ = c.Exec(ctx, "DROP ROLE IF EXISTS "+i)
	}
	_, _ = c.Exec(ctx, "DROP OWNED BY "+admin)
	_, _ = c.Exec(ctx, "DROP ROLE IF EXISTS "+admin)
}

func random(t *testing.T) string {
	t.Helper()
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// pgDetail is err with PostgreSQL's code and message, which the
// migrations' errors redact.
func pgDetail(err error) string {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		return fmt.Sprintf("%v: %s %s (%s)", err, pgErr.Code, pgErr.Message, pgErr.Where)
	}
	return err.Error()
}

// The way back of a deploy on a shared cluster: the Job backup's dump
// (deploy/kubernetes/components/instance/jobs.yaml) as the migrate login,
// the platform's Job reset (Reset, then Instance), and the Job restore's
// pg_restore as the migrate login, which owns no extension. Run with the
// test PostgreSQL's own pg_dump and pg_restore, the image's.
func TestABackupRestoresAsTheMigrateLogin(t *testing.T) {
	ctx := t.Context()
	suffix := random(t)
	admin := "provisioner_" + suffix
	server := platformServer(t)
	super := conn(t, server)
	exec(t, super, "CREATE ROLE "+admin+" LOGIN CREATEDB CREATEROLE")
	a := "acme" + suffix
	t.Cleanup(func() { cleanup(t, admin, a) })
	connectAs := func(user string) func(context.Context, string) (*pgx.Conn, error) {
		return func(ctx context.Context, database string) (*pgx.Conn, error) {
			return pgx.Connect(ctx, server+" user="+user+" dbname="+database)
		}
	}
	if err := provision.Platform(ctx, super, admin, connectAs("postgres")); err != nil {
		t.Fatalf("platform: %v", err)
	}
	asAdmin := conn(t, server+" user="+admin+" dbname=postgres")
	if err := provision.Instance(ctx, asAdmin, a, connectAs(admin)); err != nil {
		t.Fatalf("provision: %v", err)
	}
	migrate := "dbname=" + a + " user=" + provision.Login(a, "migrate")
	err := migrations.Up(ctx, server+" "+migrate, false, func(string, int) {})
	if err != nil {
		t.Fatalf("migrate: %v", pgDetail(err))
	}
	tables := func() int {
		var n int
		c := conn(t, server+" "+migrate)
		err := c.QueryRow(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname NOT IN ('pg_catalog', 'information_schema')").Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		_ = c.Close(ctx)
		return n
	}
	before := tables()
	inContainer := "host=127.0.0.1 port=5432 " + migrate
	dump := testPostgres(t, nil, "pg_dump", inContainer, "--format=custom", "--exclude-schema=pgvector", "--exclude-extension=vector")
	if err := provision.Reset(ctx, asAdmin, a); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if err := provision.Instance(ctx, asAdmin, a, connectAs(admin)); err != nil {
		t.Fatalf("provision after the reset: %v", err)
	}
	testPostgres(t, dump, "pg_restore", "--dbname="+inContainer, "--exit-on-error", "--single-transaction")
	if after := tables(); after != before || before == 0 {
		t.Errorf("%d tables after the restore, %d before", after, before)
	}
}

// testPostgres runs a client of the test PostgreSQL's image in its
// container (postgres-platform of dev/test-services.yaml) with stdin and returns its output.
func testPostgres(t *testing.T, stdin []byte, args ...string) []byte {
	t.Helper()
	compose := []string{"compose", "-p", "aiyori-test", "-f", "../../../dev/test-services.yaml", "exec", "-T", "postgres-platform"}
	cmd := osexec.CommandContext(t.Context(), "docker", append(compose, args...)...)
	cmd.Stdin = bytes.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v\n%s", args[0], err, stderr.String())
	}
	return out
}
