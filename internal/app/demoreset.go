// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/auditing"
	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/app/migrations"
	"github.com/data-insights-ai/aiyori/internal/app/settings"
	"github.com/data-insights-ai/aiyori/internal/app/switches"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identitypostgres "github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/identity/visitors"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// demoSchemas are the schemas whose tables a demo reset empties: the
// core's, every listed module's, the kill switches' (all on again), the
// outbox's and the audit log's. River's
// schema keeps its bookkeeping; only its jobs go (demoJobsTable).
var demoSchemas = func() []string {
	schemas := []string{"identity", "chat", "notify", "compliance", "switches", outbox.Schema, migrations.AuditSchema}
	for _, m := range features.List() {
		if m.Schema != nil {
			schemas = append(schemas, m.Name)
		}
	}
	return schemas
}()

// demoJobsTable is River's table of jobs: queued answers of the reset
// workspace go with it.
const demoJobsTable = migrations.JobsSchema + ".river_job"

// demoWorkspace is the workspace row the identity migrations create, which
// the reset puts back as the migrations left it; columns added later take
// their defaults.
const demoWorkspace = `DELETE FROM identity.workspace;
INSERT INTO identity.workspace (name, default_language, time_zone, channel_creation, invitations,
                                edit_window_minutes, delete_window_minutes, updated_at)
VALUES ('Aiyori', 'en', 'UTC', 'everyone', 'admins', 0, 0, now())`

// demoLockTimeout bounds how long the reset waits for the tables' locks
// that running requests hold; past it the reset fails and the next round
// tries again, instead of queueing every request behind its TRUNCATE.
const demoLockTimeout = "10s"

// resetDemo empties a demo database as the schema owner, in one
// transaction under a lock, so a scheduled and a manual reset run one
// after the other, and then the attachments' files in storageDir. It
// first runs identity's guard (identity.CheckDemo, in demo mode, on the
// transaction): a database with any account, erased ones included, but
// no demo account is a workspace and stays as it is. What expires on its
// own stays in Redis: ceremonies within minutes, command answers within
// AI_COMMAND_ANSWER_TTL, the AI spend summed from the runs within ten
// minutes (so DEMO_AI_LIMIT holds between two resets).
func resetDemo(ctx context.Context, pool *pgxbackend.Pool, storageDir string, identities func(identity.Store) *identity.Service) error {
	err := pool.InTx(ctx, func(ctx context.Context) error {
		tx := pool.Querier(ctx)
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('aiyori.demo-reset', 0))`); err != nil {
			return err
		}
		if err := identities(identitypostgres.NewStore(pool)).CheckDemo(ctx); err != nil {
			return err
		}
		tables, err := demoTables(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '"+demoLockTimeout+"'"); err != nil {
			return err
		}
		if err := truncateDemo(ctx, tx, tables); err != nil {
			return err
		}
		// Every switch is on again, on every process.
		return switches.Notify(ctx, tx)
	})
	if err != nil {
		return fmt.Errorf("demo reset: %w", err)
	}
	return emptyDir(storageDir)
}

// truncateDemo empties tables and puts the workspace row back.
func truncateDemo(ctx context.Context, tx pgxbackend.Querier, tables []string) error {
	if _, err := tx.Exec(ctx, "TRUNCATE "+strings.Join(tables, ", ")+" RESTART IDENTITY"); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, demoWorkspace)
	return err
}

// demoTables are the tables to empty, quoted: every table of demoSchemas
// but the workspace row's and the queues the switches paused, which stay
// with River's queues so the switches, all on again, resume them; and
// River's jobs.
func demoTables(ctx context.Context, tx pgxbackend.Querier) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT format('%I.%I', schemaname, tablename) FROM pg_tables
		WHERE schemaname = ANY($1) AND NOT (schemaname = 'identity' AND tablename = 'workspace')
		AND NOT (schemaname = 'switches' AND tablename = 'paused_queues') ORDER BY 1`, demoSchemas)
	if err != nil {
		return nil, err
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	return append(tables, demoJobsTable), nil
}

// emptyDir removes everything in dir, the attachments' directory, and
// keeps dir itself, the volume's mount point.
func emptyDir(dir string) error {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) == "/" {
		return redact.Safe("demo reset: STORAGE_DIR must be an absolute directory other than /")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("demo reset: %w", err)
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return fmt.Errorf("demo reset: %w", err)
		}
	}
	return nil
}

// commandCore is what a module's role gets of the core
// (module.CommandCore): the demo reset and the personas' keys on the
// database as the role's login, the schema owner for the demo role. It
// opens the pool; closePool closes it.
func commandCore(ctx context.Context, logger *slog.Logger) (core module.CommandCore, closePool func(), err error) {
	var errs []error
	demo := settings.LoadDemoConfig(&errs)
	databaseURL, storageDir := config.MustGetSecret("DATABASE_URL", ""), config.Get("STORAGE_DIR", "")
	if kind := config.Get("STORAGE", "disk"); demo.On && kind != "disk" {
		errs = append(errs, redact.Safef("the demo role empties STORAGE_DIR: demo mode needs STORAGE=disk, got %q", kind))
	}
	if databaseURL == "" {
		errs = append(errs, redact.Safe("DATABASE_URL is required"))
	}
	public, err := parsePublicURL(config.Get("PUBLIC_URL", ""))
	errs = append(errs, err)
	if err := errors.Join(errs...); err != nil {
		return core, nil, err
	}
	var opts []identity.Option
	if d := demo.Settings(nil); d != nil {
		opts = append(opts, identity.WithDemo(*d))
	}
	identities, err := cores.ResetIdentity(public, opts...)
	if err != nil {
		return core, nil, err
	}
	pool, err := pgxbackend.Connect(ctx, pgxbackend.Config{DSN: databaseURL, AfterEndTimeout: auditing.AfterEndTimeout})
	if err != nil {
		return core, nil, fmt.Errorf("connect: %w", err)
	}
	return module.CommandCore{
		Logger: logger, PublicURL: origin(public), Demo: demo.Settings(nil),
		ResetDemo: func(ctx context.Context) error { return resetDemo(ctx, pool, storageDir, identities) },
		PersonaKeys: func(ctx context.Context, until time.Time) ([]visitors.DemoCredential, func(context.Context) error, error) {
			store := identitypostgres.NewStore(pool, identitypostgres.WithOutbox(notifyingOutbox(pool).cores))
			creds, err := visitors.New(identities(store), store).MintDemoPersonaKeys(ctx, until)
			return creds, func(ctx context.Context) error { return deleteKeys(ctx, pool, creds) }, err
		},
	}, func() { _ = pool.Close() }, nil
}

// deleteKeys deletes the seed's keys as the schema owner, so nothing can
// act as a persona once the seed is done; they expire on their own should
// this fail.
func deleteKeys(ctx context.Context, pool *pgxbackend.Pool, creds []visitors.DemoCredential) error {
	ids := make([]uuid.UUID, len(creds))
	for i, cr := range creds {
		ids[i] = cr.KeyID
	}
	if _, err := pool.Querier(ctx).Exec(ctx, `DELETE FROM identity.api_keys WHERE id = ANY($1)`, ids); err != nil {
		return fmt.Errorf("demo reset: delete the seed's keys: %w", err)
	}
	return nil
}
