// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"log/slog"

	"github.com/bds421/rho-kit/core/v2/config"

	"github.com/data-insights-ai/aiyori/internal/app/migrations"
)

// migrate applies every migration set as the migrate login, which owns the
// schemas; the serving login never changes the schema. Migrations are
// allowed to be ahead, so an older release can run after a newer one
// migrated, which expand-only migrations make safe (AGENTS.md).
func migrate(logger *slog.Logger) error {
	dsn := config.MustGetSecret("DATABASE_URL", "")
	return migrations.Up(context.Background(), dsn, true, func(set string, n int) {
		logger.Info("migrations applied", slog.String("set", set), slog.Int("count", n))
	})
}
