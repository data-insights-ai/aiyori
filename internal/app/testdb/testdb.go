// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package testdb gives an integration test a database of its own, set up
// as in production: the logins of deploy/compose/postgres/init.sql, every
// migration set applied as aiyori_migrate (once, into a template each
// test's database is copied from), and a pool that connects as
// aiyori_app, so a test also proves the app login holds the rights it
// needs. It needs the test services (make test-services-up).
package testdb

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"sync"
	"testing"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/migrations"
)

// Server is the test PostgreSQL of dev/test-services.yaml; TEST_POSTGRES
// overrides it.
func Server() string {
	if dsn := os.Getenv("TEST_POSTGRES"); dsn != "" {
		return dsn
	}
	return "host=127.0.0.1 port=55470 user=postgres sslmode=disable"
}

// New creates a migrated database, dropped when the test ends, and returns
// a pool connected to it as aiyori_app, and its name.
func New(t *testing.T) (*pgxbackend.Pool, string) {
	t.Helper()
	return create(t)
}

// Pool is a pool on the database name as login, closed when the test
// ends: aiyori_work for the work role's side of a test, so it proves
// that login holds the rights the work role needs.
func Pool(t *testing.T, name, login string) *pgxbackend.Pool {
	t.Helper()
	return Connect(t, Server()+" dbname="+name+" user="+login)
}

// Connect is a pool on dsn, closed when the test ends. It refuses a
// connection taken while ctx carries an open transaction of the pool
// (rho-kit's RefuseNestedAcquire): code that holds a transaction and waits
// for a second connection wedges a shared pool under load, so the test
// fails at once and names the caller.
func Connect(t *testing.T, dsn string) *pgxbackend.Pool {
	t.Helper()
	return connectPool(t, pgxbackend.Config{DSN: dsn})
}

// Traced is a pool on the database name as aiyori_app whose statements
// tracer sees, closed when the test ends: a plan test builds the store it
// traces on it.
func Traced(t *testing.T, name string, tracer pgx.QueryTracer) *pgxbackend.Pool {
	t.Helper()
	return connectPool(t, pgxbackend.Config{DSN: Server() + " dbname=" + name + " user=aiyori_app", Tracer: tracer})
}

func connectPool(t *testing.T, cfg pgxbackend.Config) *pgxbackend.Pool {
	t.Helper()
	cfg.AllowPlaintextLoopbackForTests, cfg.RefuseNestedAcquire = true, true
	pool, err := pgxbackend.Connect(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	return pool
}

// create copies the template database into one of the test's own. A copy
// does not carry the database's owner and its CONNECT grants, so init.sql
// runs on it again, as it does on a new deployment's database.
func create(t *testing.T) (*pgxbackend.Pool, string) {
	t.Helper()
	ctx := t.Context()
	tmpl, initSQL, err := templateDatabase()
	if err != nil {
		t.Fatalf("the template database (is `make test-services-up` running?): %v", err)
	}
	name := "aiyori_test_" + randomSuffix(t)
	admin := connect(t, ctx, Server())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE "+tmpl+" OWNER aiyori_migrate"); err != nil {
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() {
		cleanupAdmin := connect(t, context.Background(), Server())
		_, _ = cleanupAdmin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
	})
	superuser := connect(t, ctx, Server()+" dbname="+name)
	if err := initDatabase(ctx, admin, superuser, initSQL); err != nil {
		t.Fatal(err)
	}
	return Connect(t, Server()+" dbname="+name+" user=aiyori_app"), name
}

// The template is made once per test binary, or found made by another
// binary of the same schema: migrating a database takes seconds, copying
// one milliseconds, and a package's tests make one database each.
var template struct {
	once    sync.Once
	name    string
	initSQL string
	err     error
}

func templateDatabase() (string, string, error) {
	template.once.Do(func() { template.name, template.initSQL, template.err = makeTemplate(context.Background()) })
	return template.name, template.initSQL, template.err
}

// Advisory locks on the shared database (postgres): initLock serializes
// init.sql across the test packages that run at once, templateLock the
// making of a template.
const (
	initLock     = 0x6f6d6f69 // "omoi"
	templateLock = 0x746d706c // "tmpl"
)

// makeTemplate returns the template of the schema this tree migrates to,
// named after a hash of init.sql, the migrations and go.sum (the
// libraries' migrations come with their versions), so worktrees sharing
// the test services each find their own. It is built under another name
// and renamed when complete, so a run that stopped halfway leaves none.
func makeTemplate(ctx context.Context) (string, string, error) {
	initSQL, err := os.ReadFile(repoFile("deploy/compose/postgres/init.sql"))
	if err != nil {
		return "", "", err
	}
	key, err := schemaKey(initSQL)
	if err != nil {
		return "", "", err
	}
	name := "aiyori_template_" + key
	admin, err := pgx.Connect(ctx, Server())
	if err != nil {
		return "", "", err
	}
	defer func() { _ = admin.Close(context.Background()) }()
	if _, err := admin.Exec(ctx, "SELECT pg_advisory_lock($1)", templateLock); err != nil {
		return "", "", err
	}
	defer func() { _, _ = admin.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", templateLock) }()
	var made bool
	if err := admin.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_database WHERE datname = $1)", name).Scan(&made); err != nil || made {
		return name, string(initSQL), err
	}
	building := name + "_building"
	if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+building+" WITH (FORCE)"); err != nil {
		return "", "", err
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+building); err != nil {
		return "", "", err
	}
	if err := buildTemplate(ctx, admin, building, string(initSQL)); err != nil {
		return "", "", err
	}
	_, err = admin.Exec(ctx, "ALTER DATABASE "+building+" RENAME TO "+name)
	return name, string(initSQL), err
}

// buildTemplate runs init.sql and every migration in the database name.
func buildTemplate(ctx context.Context, admin *pgx.Conn, name, initSQL string) error {
	superuser, err := pgx.Connect(ctx, Server()+" dbname="+name)
	if err != nil {
		return err
	}
	err = initDatabase(ctx, admin, superuser, initSQL)
	if err = errors.Join(err, superuser.Close(ctx)); err != nil {
		return err
	}
	return migrations.Up(ctx, Server()+" dbname="+name+" user=aiyori_migrate", false, func(string, int) {})
}

// schemaKey is a hash of what decides the migrated schema.
func schemaKey(initSQL []byte) (string, error) {
	h := sha256.New()
	h.Write(initSQL)
	sum, err := os.ReadFile(repoFile("go.sum"))
	if err != nil {
		return "", err
	}
	h.Write(sum)
	for _, set := range migrations.Sets() {
		h.Write([]byte("\x00" + set.Table + "\x00"))
		if set.Dir == nil {
			continue
		}
		err := fs.WalkDir(set.Dir, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := fs.ReadFile(set.Dir, p)
			h.Write([]byte(p + "\x00" + strconv.Itoa(len(b)) + "\x00"))
			h.Write(b)
			return err
		})
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:8]), nil
}

// initDatabase runs init.sql in the database superuser is connected to.
// Its logins belong to the whole server, and on a fresh one two packages
// would both see a login missing and both create it, the second failing
// on pg_authid's unique name. An advisory lock lives in one database, so
// it is taken on admin's connection to the database every package shares.
func initDatabase(ctx context.Context, admin, superuser *pgx.Conn, initSQL string) error {
	if _, err := admin.Exec(ctx, "SELECT pg_advisory_lock($1)", initLock); err != nil {
		return fmt.Errorf("lock init.sql: %w", err)
	}
	defer func() { _, _ = admin.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", initLock) }()
	if _, err := superuser.Exec(ctx, initSQL); err != nil {
		return fmt.Errorf("init.sql: %w", err)
	}
	return nil
}

func connect(t *testing.T, ctx context.Context, dsn string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect to the test PostgreSQL (make test-services-up): %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}
func randomSuffix(t *testing.T) string {
	t.Helper()
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// repoFile finds path from the test's working directory upwards.
func repoFile(path string) string {
	dir, _ := os.Getwd()
	for range 8 {
		candidate := dir + "/" + path
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
		dir += "/.."
	}
	panic(fmt.Sprintf("testdb: %s not found above the working directory", path))
}
