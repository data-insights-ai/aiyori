// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package testdb

import (
	"context"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/migrations"
)

// Release creates a database migrated as a release before this tree was:
// last names, by a set's version table, the number of that release's
// last migration of the set, 0 for a set it did not have yet; a set not
// named migrates in full (the libraries' and the database's own). It
// returns a pool as aiyori_app and the migrate login's address, with which
// the test upgrades it (migrations.Up), and drops the database when the
// test ends.
func Release(t *testing.T, last map[string]int) (*pgxbackend.Pool, string) {
	t.Helper()
	ctx := t.Context()
	// The template's init.sql makes the logins the database is owned by,
	// which a fresh cluster has not yet.
	_, initSQL, err := templateDatabase()
	if err != nil {
		t.Fatalf("the template database (is `make test-services-up` running?): %v", err)
	}
	name := "aiyori_test_" + randomSuffix(t)
	admin := connect(t, ctx, Server())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name+" OWNER aiyori_migrate"); err != nil {
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() {
		cleanupAdmin := connect(t, context.Background(), Server())
		_, _ = cleanupAdmin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
	})
	if err := initDatabase(ctx, admin, connect(t, ctx, Server()+" dbname="+name), initSQL); err != nil {
		t.Fatal(err)
	}
	var sets []migrations.Set
	for _, set := range migrations.Sets() {
		n, named := last[set.Table]
		switch {
		case !named:
			sets = append(sets, set)
		case n > 0:
			set.Dir = upTo(t, set.Dir, n)
			sets = append(sets, set)
		}
	}
	dsn := Server() + " dbname=" + name + " user=aiyori_migrate"
	if err := migrations.UpSets(ctx, dsn, sets, false, func(string, int) {}); err != nil {
		t.Fatalf("migrate as the release before: %v", err)
	}
	return Connect(t, Server()+" dbname="+name+" user=aiyori_app"), dsn
}

// upTo is dir with its migrations numbered n at most.
func upTo(t *testing.T, dir fs.FS, n int) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	err := fs.WalkDir(dir, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		number, _, _ := strings.Cut(path.Base(p), "_")
		if v, err := strconv.Atoi(number); err != nil || v > n {
			return nil //nolint:nilerr // a file of no number, or a later one, is left out
		}
		b, err := fs.ReadFile(dir, p)
		out[p] = &fstest.MapFile{Data: b}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// initFile makes the logins and grants of a new deployment's database.
const initFile = "deploy/compose/postgres/init.sql"
