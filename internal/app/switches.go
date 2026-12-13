// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	kitapp "github.com/bds421/rho-kit/app/v2"
	"github.com/bds421/rho-kit/core/v2/config"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/app/settings"
	"github.com/data-insights-ai/aiyori/internal/app/switches"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// switchSettings are a role's own settings of the kill switches: each of
// api and work reads its own environment.
type switchSettings struct {
	// off are the switches SWITCHED_OFF holds off on this process,
	// whatever admins set.
	off []string
	// reread is how often the process reads the switches again without a
	// change telling it to (SWITCHES_REREAD).
	reread time.Duration
}

func loadSwitchSettings(errs *[]error) switchSettings {
	return switchSettings{
		off:    module.List(config.Get("SWITCHED_OFF", "")),
		reread: settings.Duration("SWITCHES_REREAD", switches.DefaultReread, errs),
	}
}

// startSwitches reads the kill switches before the role serves or works,
// and keeps them current while it runs (switches.Set.Listen and Keep). A
// SWITCHED_OFF name that is no switch, or a database that cannot be read,
// stops the role.
func startSwitches(infra kitapp.Infrastructure, pool *pgxbackend.Pool, s switchSettings, logger *slog.Logger) (*switches.Set, error) {
	set, err := switches.NewSet(pool, features.List(), s.off, logger)
	if err != nil {
		return nil, err
	}
	if err := set.Reload(context.Background()); err != nil {
		return nil, err
	}
	infra.Background("switches-listen", set.Listen)
	infra.Background("switches-keep", set.Keep(s.reread))
	return set, nil
}

// jobsAndSwitches are the api's insert-only job client and its kill
// switches (startSwitches), both needed before the modules are built.
func (cfg serveConfig) jobsAndSwitches(infra kitapp.Infrastructure, pool *pgxbackend.Pool, logger *slog.Logger) (*river.Client[pgx.Tx], *switches.Set, error) {
	insert, err := jobRegistry().InsertOnly(pool.Pool(), logger)
	if err != nil {
		return nil, nil, fmt.Errorf("job queue: %w", err)
	}
	set, err := startSwitches(infra, pool, cfg.switches, logger)
	if err != nil {
		return nil, nil, fmt.Errorf("switches: %w", err)
	}
	return insert, set, nil
}
