// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the drafts module's composition root
// (docs/adr/0018-feature-modules.md): it builds the service on its store
// and the chat service and offers it to the scheduled messages module,
// whose summary counts the drafts.
package wire

import (
	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/internal/postgres"
)

// Name is the module's name: its schema and its fragment.
const Name = drafts.ModuleName

// Module is the drafts module on its PostgreSQL store.
func Module() module.Module {
	return On(func(core module.Core) drafts.Store {
		return postgres.NewStore(core.Pool, core.Events)
	})
}

// On is the module on the store newStore builds; wiretest passes the
// in-memory one.
func On(newStore func(module.Core) drafts.Store) module.Module {
	return module.Module{
		Name:   Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		Configure: func(env *module.Env) module.Build {
			// DRAFT_MAX_AGE: how long a draft is kept after it was last saved.
			maxAge := env.Duration("DRAFT_MAX_AGE", drafts.DefaultMaxAge)
			return func(core module.Core) (module.Provides, error) {
				s := drafts.NewService(newStore(core), core.ChatParts.Messages)
				return module.Provides{
					API:      api.DraftsPart{DraftsOperations: httpapi.NewHandlers(s)},
					Status:   httpapi.Status,
					Detail:   httpapi.Detail,
					Personal: httpapi.Personal(s, maxAge),
					Offers:   s,
				}, nil
			}
		},
	}
}
