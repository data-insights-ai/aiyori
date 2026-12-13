// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the reminders module's composition root
// (docs/adr/0018-feature-modules.md): it reads REMINDERS_INTERVAL, builds
// the service on its store, the chat service and identity, runs the round
// that marks reminders due in the api and offers the service to the
// modules that remind (memory, assistant) in the api and the work role.
package wire

import (
	"time"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/internal/postgres"
)

// Name is the module's name: its schema, its fragment and its settings'
// prefix.
const Name = reminders.ModuleName

// Module is the reminders module on its PostgreSQL store.
func Module() module.Module {
	return On(func(core module.Core) reminders.Store {
		return postgres.NewStore(core.Pool, core.Events)
	})
}

// On is the module on the store newStore builds; wiretest passes the
// in-memory one.
func On(newStore func(module.Core) reminders.Store) module.Module {
	return module.Module{
		Name:   Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		Configure: func(env *module.Env) module.Build {
			every := env.Duration("REMINDERS_INTERVAL", reminders.DefaultInterval)
			return func(core module.Core) (module.Provides, error) { return build(core, newStore(core), every), nil }
		},
		Work: func(*module.Env) module.WorkBuild {
			return func(core module.Core) (module.Work, error) {
				return module.Work{Offers: reminders.NewService(newStore(core), core.Chat, core.Accounts())}, nil
			}
		},
	}
}

func build(core module.Core, store reminders.Store, every time.Duration) module.Provides {
	s := reminders.NewService(store, core.Chat, core.Accounts())
	if core.Background != nil {
		core.Background("reminders", module.Round(core.Logger, "reminders round", every, s.RunDue))
	}
	return module.Provides{
		API:      api.RemindersPart{RemindersOperations: httpapi.NewHandlers(s)},
		Status:   httpapi.Status,
		Detail:   httpapi.Detail,
		Personal: httpapi.Personal(s),
		Offers:   s,
	}
}
