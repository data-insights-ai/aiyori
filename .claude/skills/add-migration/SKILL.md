---
name: add-migration
description: Add an Aiyori database migration that is expand-only, grants each login exactly what it uses, and lives in the owning module's schema. Use for every schema change.
---

# Add a migration

1. **Where.** Migrations belong to the package that owns the tables, in
   goose format with `-- +goose Up` only, named `NNNNN_<what>.sql`; the
   schema is named after the owner.
   - A feature module (ADR 0018):
     `internal/modules/<name>/internal/postgres/migrations/`. Its
     `wire/module.go` hands them to the core as `module.Schema{Migrations,
     Rights}`, embedded in its `postgres` package; the migrate role
     applies them after the core's, with the version table
     `public.<name>_migrations`. A module that gets its first table adds
     its `Schema` and its personal-data part (`module.Personal`: `None`,
     or `Export` and `Erase`), which `module.BuildAll` refuses to miss.
   - A core package: `internal/<package>/postgres/migrations/`, listed in
     `internal/app/migrations`.
2. **Expand only.** Each set's history starts at its baseline, `00001`:
   today's schema written out by hand. Never change a migration that a host
   ran; add the next one. Add tables, columns, indexes, constraints that
   hold for existing rows. The release before this one must keep
   working on the new schema, because a rollback does not undo
   migrations. Something that removes, renames, retypes or tightens, or
   that the release before cannot read through (a column it reads and
   this one no longer writes), declares on its first line
   `-- contract: vX.Y.Z <why>`, where vX.Y.Z is the first release that no
   longer uses what it removes, and the why says what a rollback then
   does. A check that only accepts more (a new enum value) is no
   contraction: drop it and add the wider one under the same name, `NOT
   VALID`, and declare `-- widens: <constraint> <why>` instead; the
   review checks that the new check is wider.
   **Short locks.** The release before serves while a migration runs,
   so a statement on a table an earlier migration created never stops
   its readers and writers: every file in a transaction starts with
   `SET LOCAL lock_timeout = '5s';` (a deploy that waits longer fails and
   is run again, instead of queueing every query behind it); a foreign
   key or check is added `NOT VALID` and validated with
   `VALIDATE CONSTRAINT` in the next migration, never the same file; a
   new column comes without `REFERENCES`, `CHECK`, `UNIQUE` or
   `PRIMARY KEY`, which follow as constraints; `SET NOT NULL` only
   after a `VALIDATE CONSTRAINT`, in the same file, of a
   `CHECK (c IS NOT NULL)` named after the column that an earlier
   migration added `NOT VALID`; a column's type never changes in
   place (a new column takes its place); a unique key or primary key is
   added `USING INDEX` of an index built before; an index on a table
   that exists is built concurrently in a file of its own:
   `-- +goose NO TRANSACTION`,
   `-- squawk-disable-assume-in-transaction` and `SET lock_timeout =
   '5s';` (no transaction, so not `LOCAL`), then `DROP INDEX
   CONCURRENTLY IF EXISTS <schema>.<index>;` and `CREATE INDEX
   CONCURRENTLY <index> ON <schema>.<table> ...` without `IF NOT EXISTS`,
   which would keep an invalid index a failed build (lock_timeout) left
   behind forever. That drop of an index this file introduces (no other
   migration of any set creates it), qualified with the table's schema
   and right before the create of the same name, removes only what the
   file builds: it needs no `-- contract:` line, so the release before keeps
   running during the upgrade.
   `make migrations-lint` checks it with Squawk (`.squawk.toml`), and
   `internal/app/migrations/locks_test.go` what Squawk lacks (the
   inline `CHECK`, `LOCAL` without a transaction, that the `NOT NULL`
   check is one); the `excluded_paths` of `.squawk.toml` are the
   migrations hosts ran before the check, frozen by that test.
3. **Grants.** Every new table, sequence or function grants each login
   exactly what its code uses (`aiyori_app` for the api, `aiyori_work`
   for the work role, `aiyori_audit_retention` for `audit-prune`). No
   default privileges. The snapshots are split by schema: a module's in
   `internal/modules/<name>/internal/postgres/rights.txt` (and
   `rights-work.txt` when the work role has any), the core's in
   `internal/app/migrations/rights*.txt`. Rewrite them and review their
   diff: `go test -tags integration ./internal/app/migrations -update-rights`
   (after `make test-services-up`), then
   `git diff -- '*rights*.txt'`. Without this the integration run fails.
4. **Queries.** Write the SQL in the `postgres/queries/` beside the
   migrations and run `make generate`, which writes `sqlc.yaml` from the
   directories and runs sqlc.
5. **Tests.** The adapter's integration test covers the new queries,
   on a database from `internal/app/testdb`. Lint and unit tests only
   here; the integration suite runs batched on merged `main`.

## Done when

```sh
make check-generated lint test
```

It passes, and the rights snapshots changed only as intended.
