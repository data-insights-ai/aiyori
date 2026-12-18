// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the gifs module's composition root
// (docs/adr/0018-feature-modules.md): it builds the GIF search on its
// store, GIPHY through the egress client and the key's sealer over
// SECRETS_KEK, and returns what the module provides to the core: its
// operations and the /gif command. Only the module list in internal/app
// imports it.
package wire

import (
	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/crypto/v2/envelope"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/gifs"
	"github.com/data-insights-ai/aiyori/internal/modules/gifs/internal/giphy"
	"github.com/data-insights-ai/aiyori/internal/modules/gifs/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/gifs/internal/postgres"
)

// Name is the module's name: its schema and fragment.
const Name = gifs.ModuleName

// sealPurpose binds the provider's key to its use under SECRETS_KEK.
const sealPurpose = "aiyori/gif-provider-key"

// Module is the GIF search, on the module's schema.
func Module() module.Module {
	return On(func(core module.Core) gifs.Store { return postgres.NewStore(core.Pool, core.Events) })
}

// On is the module on the store newStore builds; wiretest passes its
// in-memory one.
func On(newStore func(module.Core) gifs.Store) module.Module {
	build := func(core module.Core) (module.Provides, error) {
		if core.Secrets == nil || core.Egress == nil {
			return module.Provides{}, redact.Safe("the GIF search needs SECRETS_KEK and the egress client")
		}
		service := gifs.NewService(gifs.Ports{
			Store:     newStore(core),
			Providers: map[string]gifs.Provider{gifs.DefaultProvider: giphy.New(core.Egress)},
			Sealer:    envelope.NewBox(core.Secrets, sealPurpose), Audit: core.Audit,
			Demo: core.Identity != nil && core.Identity.Demo(),
		})
		return module.Provides{
			API:           api.GifsPart{GifsOperations: httpapi.NewHandlers(service)},
			Status:        httpapi.Status,
			Detail:        httpapi.Detail,
			SlashCommands: gifs.NewCommands(service),
			Personal:      module.Personal{None: "who asks and keeps nothing, and who last changed the settings is the audit log's record"},
		}, nil
	}
	return module.Module{
		Name: Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights(),
			Sealed: []module.Sealed{{Table: "gifs.settings", Column: "sealed_key", RowKey: "id", Key: module.SecretsKey}}},
		Configure: func(*module.Env) module.Build { return build },
	}
}
