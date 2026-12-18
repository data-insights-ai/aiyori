// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package provision

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"

	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/jackc/pgx/v5"
)

// Run prepares an instance's database on a shared PostgreSQL
// cluster (ADR 0034) as the administrator ADMIN_DATABASE_URL names:
// `provision -instance <name>` before every deploy, with -reset before the
// restore of its backup, `provision -platform
// -admin <role>` once per cluster as its superuser, with -rotate-admin
// <old> to hand the platform from the administrator old to role. The URL names the
// cluster's maintenance database; the instance's is the same URL with its
// name.
func Run(logger *slog.Logger, args []string) error {
	flags := flag.NewFlagSet("provision", flag.ContinueOnError)
	instance := flags.String("instance", "", "the instance, also its database's name")
	platform := flags.Bool("platform", false, "prepare the cluster once, as its superuser")
	admin := flags.String("admin", "", "with -platform: the administrator who provisions instances")
	reset := flags.Bool("reset", false, "with -instance: drop its database first, for the restore of its backup")
	rotate := flags.String("rotate-admin", "", "with -platform: the administrator -admin takes over from")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *platform == (*instance != "") || *platform && *admin == "" || *platform && *reset || !*platform && *rotate != "" {
		return errors.New("provision: -instance <name> [-reset], or -platform -admin <role> [-rotate-admin <old>]")
	}
	dsn := config.MustGetSecret("ADMIN_DATABASE_URL", "")
	if dsn == "" {
		return redact.Safe("provision: ADMIN_DATABASE_URL is required")
	}
	base, err := pgx.ParseConfig(dsn)
	if err != nil {
		return redact.WrapSafe("provision: ADMIN_DATABASE_URL", err)
	}
	connect := func(ctx context.Context, database string) (*pgx.Conn, error) {
		c := base.Copy()
		if database != "" {
			c.Database = database
		}
		conn, err := pgx.ConnectConfig(ctx, c)
		if err != nil {
			return nil, fmt.Errorf("provision: connect to %q: %w", c.Database, err)
		}
		return conn, nil
	}
	ctx := context.Background()
	db, err := connect(ctx, "")
	if err != nil {
		return err
	}
	defer func() { _ = db.Close(context.Background()) }()
	if *platform {
		return provisionPlatform(ctx, logger, db, *admin, *rotate, connect)
	}
	return provisionInstance(ctx, logger, db, *instance, *reset, connect)
}

// provisionInstance is Run's -instance: the reset first when asked.
func provisionInstance(ctx context.Context, logger *slog.Logger, db *pgx.Conn, instance string, reset bool,
	connect func(ctx context.Context, database string) (*pgx.Conn, error)) error {
	if reset {
		if err := Reset(ctx, db, instance); err != nil {
			return err
		}
		logger.Info("instance's database dropped for its restore", slog.String("instance", instance))
	}
	if err := Instance(ctx, db, instance, connect); err != nil {
		return err
	}
	logger.Info("instance provisioned", slog.String("instance", instance))
	return nil
}

// provisionPlatform is Run's -platform: with old, the platform is handed
// from the administrator old to admin.
func provisionPlatform(ctx context.Context, logger *slog.Logger, db *pgx.Conn, admin, old string,
	connect func(ctx context.Context, database string) (*pgx.Conn, error)) error {
	if old != "" {
		if err := RotateAdmin(ctx, db, old, admin, connect); err != nil {
			return err
		}
		logger.Info("platform handed to another administrator", slog.String("from", old), slog.String("admin", admin))
		return nil
	}
	if err := Platform(ctx, db, admin, connect); err != nil {
		return err
	}
	logger.Info("cluster prepared for instances", slog.String("admin", admin))
	return nil
}
