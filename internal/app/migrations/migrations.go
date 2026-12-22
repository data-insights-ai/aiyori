// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package migrations lists every migration set the migrate role applies,
// in order, and applies them. The database-wide set lives here; each
// module's set comes from its postgres package and has its own version
// table. A module's schema is created by its first migration, so the
// version tables live in public.
package migrations

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/bds421/rho-kit/data/idempotency/pgstore/v2"
	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	kitoutbox "github.com/bds421/rho-kit/infra/outbox/postgres/v2"
	kitmigrate "github.com/bds421/rho-kit/infra/v2/sqldb/migrate"
	kitauditlog "github.com/bds421/rho-kit/observability/auditlog/postgres/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/app/idempotency"
	chatpostgres "github.com/data-insights-ai/aiyori/internal/chat/postgres"
	compliancepostgres "github.com/data-insights-ai/aiyori/internal/compliance/postgres"
	identitypostgres "github.com/data-insights-ai/aiyori/internal/identity/postgres"
	notifypostgres "github.com/data-insights-ai/aiyori/internal/notify/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed database/*.sql
var database embed.FS

//go:embed outbox/*.sql
var outboxRights embed.FS

//go:embed audit/*.sql
var auditRights embed.FS

//go:embed jobs/*.sql
var jobsRights embed.FS

//go:embed idempotency/*.sql
var idempotencyRights embed.FS

//go:embed switches/*.sql
var switchesMigrations embed.FS

// JobsSchema is the schema of River's tables.
const JobsSchema = "jobs"

// AuditSchema is the schema of rho-kit's audit log tables; its store names
// them in it (kitauditlog.WithSchema).
const AuditSchema = "audit"

// AuditHandoverSchema holds an outbox of rho-kit's of its own, in which the
// work role hands its audit entries to the api (auditing.Handover): apart
// from the outbox of live events and notifications, so a burst of entries
// never fills that relay's claims.
const AuditHandoverSchema = "audit_handover"

// Set is one independently versioned tree of goose migrations.
type Set struct {
	// Table is the goose version table, schema-qualified.
	Table string
	Dir   fs.FS
	// Vendor marks a library's own migrations (rho-kit): they follow its
	// naming and rules, not ours, and are not changed here.
	Vendor bool
	// Schema is where a vendor set's objects go: its migrations run on
	// connections whose search_path is only this schema, so nothing of it
	// lands in public; rho-kit's outbox and audit log migrations also name
	// theirs.
	Schema string
	// Apply runs a library's migrations that are no goose files (River's,
	// which keep their own version table) instead of Dir; it returns how
	// many it applied.
	Apply func(ctx context.Context, db *sql.DB) (int, error)
}

// Sets returns the migration sets in the order they are applied: the
// database's, the libraries', the core's and then every listed module's
// (internal/app/features).
func Sets() []Set {
	sets := []Set{
		{Table: "public.database_migrations", Dir: sub(database, "database")},
		{Table: "public.outbox_migrations", Dir: outboxMigrationsIn(outbox.Schema), Vendor: true, Schema: outbox.Schema},
		{Table: "public.outbox_rights_migrations", Dir: sub(outboxRights, "outbox")},
		{Table: "public.audit_migrations", Dir: auditMigrations(), Vendor: true, Schema: AuditSchema},
		{Table: "public.audit_handover_migrations", Dir: outboxMigrationsIn(AuditHandoverSchema), Vendor: true, Schema: AuditHandoverSchema},
		{Table: "public.audit_rights_migrations", Dir: sub(auditRights, "audit")},
		{Table: JobsSchema + ".river_migration", Vendor: true, Schema: JobsSchema, Apply: func(ctx context.Context, db *sql.DB) (int, error) {
			return periodic.Migrate(ctx, db, JobsSchema)
		}},
		{Table: "public.jobs_rights_migrations", Dir: sub(jobsRights, "jobs")},
		{Table: "public.idempotency_migrations", Dir: sub(pgstore.Migrations, "migrations"), Vendor: true, Schema: idempotency.Schema},
		{Table: "public.idempotency_rights_migrations", Dir: sub(idempotencyRights, "idempotency")},
		{Table: "public.switches_migrations", Dir: sub(switchesMigrations, "switches")},
		{Table: "public.identity_migrations", Dir: identitypostgres.Migrations()},
		{Table: "public.chat_migrations", Dir: chatpostgres.Migrations()},
		{Table: "public.notify_migrations", Dir: notifypostgres.Migrations()},
		{Table: "public.compliance_migrations", Dir: compliancepostgres.Migrations()},
	}
	for _, m := range features.List() {
		if m.Schema != nil {
			sets = append(sets, Set{Table: "public." + m.Name + "_migrations", Dir: m.Schema.Migrations})
		}
	}
	return sets
}

// Up applies every set as the login of dsn, each on connections of its
// own, so a vendor set's search_path holds for all of its statements, the
// ones outside a transaction included. allowAhead lets an older release
// run after a newer one migrated (expand-only migrations make it safe);
// applied hears how many migrations each set applied.
func Up(ctx context.Context, dsn string, allowAhead bool, applied func(set string, n int)) error {
	return UpSets(ctx, dsn, Sets(), allowAhead, applied)
}

// UpSets is Up of sets: a test migrates a database as a release before
// did, by sets that hold that release's migrations only.
func UpSets(ctx context.Context, dsn string, sets []Set, allowAhead bool, applied func(set string, n int)) error {
	for _, set := range sets {
		config, err := pgx.ParseConfig(dsn)
		if err != nil {
			return fmt.Errorf("database address: %w", err)
		}
		if set.Schema != "" {
			config.RuntimeParams["search_path"] = set.Schema
		}
		db := stdlib.OpenDB(*config)
		var n int
		if set.Apply != nil {
			n, err = set.Apply(ctx, db)
		} else {
			n, err = kitmigrate.Up(ctx, db, kitmigrate.Config{Dir: set.Dir, TableName: set.Table, AllowAhead: allowAhead})
		}
		err = errors.Join(err, db.Close())
		if err != nil {
			return fmt.Errorf("migrate %s: %w", set.Table, err)
		}
		applied(set.Table, n)
	}
	return nil
}

// outboxMigrationsIn are rho-kit's outbox migrations, creating its tables in
// schema.
func outboxMigrationsIn(schema string) fs.FS {
	set, err := kitoutbox.MigrationsInSchema(schema)
	if err != nil {
		panic("migrations: " + err.Error()) // only a wrong literal above
	}
	return sub(set, "migrations")
}

// auditMigrations are rho-kit's audit log migrations, creating its tables
// in AuditSchema.
func auditMigrations() fs.FS {
	set, err := kitauditlog.MigrationsInSchema(AuditSchema)
	if err != nil {
		panic("migrations: " + err.Error()) // only a wrong literal above
	}
	return sub(set, "migrations")
}

func sub(fsys fs.FS, dir string) fs.FS {
	out, err := fs.Sub(fsys, dir)
	if err != nil {
		panic("migrations: " + err.Error()) // only a wrong literal above
	}
	return out
}
