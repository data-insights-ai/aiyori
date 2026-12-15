// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the workflows module's composition root
// (docs/adr/0018-feature-modules.md): it builds the service on its store,
// the chat service and identity, and returns the operations and the
// module's personal data. Only the module list in internal/app imports it.
package wire

import (
	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres"
)

// Name is the module's name: its schema, fragment and kill switch.
const Name = workflows.ModuleName

// Module is the workflows module on its PostgreSQL store.
func Module() module.Module {
	return On(func(core module.Core) workflows.Store { return postgres.NewStore(core.Pool, core.Events) })
}

// On is the module on the store newStore builds; wiretest passes the
// in-memory one.
func On(newStore func(module.Core) workflows.Store) module.Module {
	return module.Module{
		Name:   Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		Configure: func(*module.Env) module.Build {
			return func(core module.Core) (module.Provides, error) { return build(core, newStore(core)), nil }
		},
	}
}

func build(core module.Core, store workflows.Store) module.Provides {
	s := workflows.NewService(workflows.Ports{Store: store, Chat: core.Chat, Accounts: core.Identity, Audit: core.Audit})
	return module.Provides{
		API:      api.WorkflowsPart{WorkflowsOperations: httpapi.NewHandlers(s)},
		Status:   httpapi.Status,
		Detail:   httpapi.Detail,
		Personal: httpapi.Personal(s),
	}
}
