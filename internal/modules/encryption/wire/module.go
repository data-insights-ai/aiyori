// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the encryption module's composition root
// (docs/adr/0018-feature-modules.md): it builds the account, devices and
// groups parts on their store and chat, and hands chat the groups part as
// its delivery service (module.Ports.Epochs), without which chat takes no
// encrypted channel, and for the keys of the devices in its groups
// (SeatKeys). Only the module list in internal/app imports it.
package wire

import (
	"time"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/account"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/devices"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/mlsgroups"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/internal/postgres"
)

// Name is the module's name: its schema, fragment and tag.
const Name = encryption.ModuleName

// The keyed limiters of the groups part (On declares them): KeyPackage claims per claimer and device, reports of commits per
// member and per member, channel and poster, and group resets per channel
// and per member and channel.
const (
	ClaimLimiter       = "key-package-claims"
	SkipLimiter        = "commit-skips"
	ReportLimiter      = "commit-reports"
	ResetLimiter       = "group-resets"
	MemberResetLimiter = "member-group-resets"
	// RegistrationLimiter bounds a person's device registrations a day.
	RegistrationLimiter = "device-registrations"
)

// Stores are the parts' stores.
type Stores struct {
	Account account.Store
	Devices devices.Store
	Groups  mlsgroups.Store
}

// Module is the encryption module on its PostgreSQL store.
func Module() module.Module {
	return On(func(core module.Core) Stores {
		s := postgres.NewStore(core.Pool, core.Events)
		return Stores{Account: s.Account(), Devices: s.Devices(), Groups: s.Groups()}
	})
}

// On is the module on the stores newStores builds; wiretest passes the
// in-memory ones.
func On(newStores func(module.Core) Stores) module.Module {
	return module.Module{
		Name: Name,
		// Switched off, members would stop getting into end-to-end encrypted
		// conversations, which no switch-on restores.
		AlwaysOn: true,
		Schema:   &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		// A member takes a device's KeyPackages at most 10 times an hour, so
		// nobody empties its supply; reports at most 30 commits a minute and one
		// poster's at most 5 times an hour; resets a channel's group at most
		// once a day, which is reset at most 3 times a day; and registers at
		// most 10 devices a day (ADR 0006).
		Limits: []module.Limit{
			{Name: ClaimLimiter, Count: 10, Window: time.Hour},
			{Name: SkipLimiter, Count: 30, Window: time.Minute},
			{Name: ReportLimiter, Count: 5, Window: time.Hour},
			{Name: ResetLimiter, Count: 3, Window: 24 * time.Hour},
			{Name: MemberResetLimiter, Count: 1, Window: 24 * time.Hour},
			{Name: RegistrationLimiter, Count: 10, Window: 24 * time.Hour},
		},
		Configure: func(*module.Env) module.Build {
			return func(core module.Core) (module.Provides, error) {
				stores := newStores(core)
				keys := account.New(stores.Account, core.Audit, time.Now)
				registrations, err := core.LimiterOf(RegistrationLimiter)
				if err != nil {
					return module.Provides{}, err
				}
				devs := devices.New(stores.Devices, keys, core.Audit, registrations, time.Now)
				limits, err := limitersOf(core)
				if err != nil {
					return module.Provides{}, err
				}
				g := mlsgroups.New(stores.Groups, core.Chat, devs, keys, core.Audit, limits, time.Now)
				return module.Provides{
					API:      api.EncryptionPart{EncryptionOperations: httpapi.NewHandlers(keys, devs, g)},
					Status:   httpapi.Status,
					Detail:   httpapi.Detail,
					Ports:    module.Ports{Epochs: g, SeatKeys: g},
					Personal: httpapi.Personal(keys, devs),
				}, nil
			}
		},
	}
}

// limitersOf are the groups part's limiters; none in a core without
// limiters (a test's fakes).
func limitersOf(core module.Core) (mlsgroups.Limiters, error) {
	var out mlsgroups.Limiters
	for name, l := range map[string]*encryption.Limiter{
		ClaimLimiter: &out.Claims, SkipLimiter: &out.Skips, ReportLimiter: &out.Reports, ResetLimiter: &out.Resets, MemberResetLimiter: &out.MemberResets,
	} {
		limiter, err := core.LimiterOf(name)
		if err != nil {
			return mlsgroups.Limiters{}, err
		}
		if limiter != nil { // a nil module.Limiter would be a limiter that is set
			*l = limiter
		}
	}
	return out, nil
}
