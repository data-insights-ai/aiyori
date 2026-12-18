// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the scanning module's composition root
// (docs/adr/0018-feature-modules.md): it builds the settings on their
// store and the ICAP client on the egress client's scanner dialer, and
// returns the operations and chat's port files.Scanner. Only the module
// list in internal/app imports it.
package wire

import (
	"errors"
	"time"

	"github.com/bds421/rho-kit/core/v2/redact"
	rlredis "github.com/bds421/rho-kit/data/ratelimit/redis/v2"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/scanning"
	"github.com/data-insights-ai/aiyori/internal/modules/scanning/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/scanning/internal/icap"
	"github.com/data-insights-ai/aiyori/internal/modules/scanning/internal/postgres"
)

// Name is the module's name: its schema and fragment.
const Name = scanning.ModuleName

// The scanner's time for one file, upload and verdict
// (SCANNING_TIMEOUT): long enough for the largest file over a slow link,
// and within the lease of chat's scan queue (files.scanLease, 3 minutes).
const (
	defaultTimeout = time.Minute
	maxTimeout     = 2 * time.Minute
)

// Module is the scanning, on the module's schema.
func Module() module.Module {
	return On(func(core module.Core) scanning.Store { return postgres.NewStore(core.Pool, core.Events) })
}

// On is the module on the store newStore builds; wiretest passes its
// in-memory one.
func On(newStore func(module.Core) scanning.Store) module.Module {
	return module.Module{
		Name:   Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		Configure: func(env *module.Env) module.Build {
			timeout := env.Duration("SCANNING_TIMEOUT", defaultTimeout)
			if timeout > maxTimeout {
				env.Fail(redact.Safef("SCANNING_TIMEOUT must be at most %s, got %s", maxTimeout, timeout))
			}
			return func(core module.Core) (module.Provides, error) { return build(core, newStore(core), timeout) }
		},
	}
}

func build(core module.Core, store scanning.Store, timeout time.Duration) (module.Provides, error) {
	if core.Egress == nil {
		return module.Provides{}, errors.New("the scanning needs the egress client")
	}
	ports := scanning.Ports{
		Store: store, Scanner: icap.New(core.Egress.Scanner(), timeout), Audit: core.Audit, Logger: core.Logger,
		On:      func() bool { return core.On(Name) },
		Demo:    core.Identity != nil && core.Identity.Demo(),
		Timeout: timeout,
	}
	// A role without identity's or chat's files tells no admin and
	// counts nothing (a nil pointer in an interface would not be nil).
	if core.Identity != nil {
		ports.People = core.Identity
	}
	if core.ChatParts.Files != nil {
		ports.Progress = core.ChatParts.Files
	}
	// The pace counts in Redis, so backfillPerMinute holds for the
	// workspace, whichever api replica checks the file.
	if core.Redis != nil {
		ports.Pacer = func(perMinute int) scanning.Pacer {
			return rlredis.New(core.Redis, time.Minute, perMinute, rlredis.WithKeyPrefix("aiyori:pace:"))
		}
	}
	service := scanning.NewService(ports)
	return module.Provides{
		API:      api.ScanningPart{ScanningOperations: httpapi.NewHandlers(service)},
		Status:   httpapi.Status,
		Detail:   httpapi.Detail,
		Ports:    module.Ports{Scanner: service},
		Personal: module.Personal{None: "keeps no file; who last changed the settings is the audit log's record"},
	}, nil
}
