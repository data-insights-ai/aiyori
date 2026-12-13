// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the previews module's composition root
// (docs/adr/0018-feature-modules.md): it builds the service on its
// adapters, starts its worker and returns what the module provides to the
// core: chat's Previews port and the outbox events it hears. Only the
// module list in internal/app imports it.
package wire

import (
	"context"
	"time"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/previews"
	"github.com/data-insights-ai/aiyori/internal/modules/previews/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/previews/internal/page"
	"github.com/data-insights-ai/aiyori/internal/modules/previews/internal/postgres"
)

// Name is the module's name: its schema and fragment.
const Name = "previews"

// interval is how often the worker looks for previews it was not woken
// for (retries, expired leases).
const interval = 30 * time.Second

// Module is the link previews, on the module's schema.
func Module() module.Module {
	return On(func(core module.Core) previews.Store { return postgres.NewStore(core.Pool, core.Events) })
}

// On is the module on the store newStore builds; wiretest passes its
// fake, Module the schema.
func On(newStore func(module.Core) previews.Store) module.Module {
	return module.Module{
		Name:      Name,
		Schema:    &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		Configure: func(*module.Env) module.Build { return builder(newStore) },
	}
}

// builder answers the operation everywhere; on a demo instance, where
// nothing a visitor posts may lead to an outside call, it hears of no
// message and fetches nothing, and chat keeps its no-op port.
func builder(newStore func(module.Core) previews.Store) module.Build {
	return func(core module.Core) (module.Provides, error) {
		wake := make(chan struct{}, 1)
		public := "" // none in a core of fakes
		if core.PublicURL != nil {
			public = core.PublicURL.String()
		}
		service := previews.NewService(previews.Ports{
			Store: newStore(core), Fetcher: page.New(core.PreviewClient),
			Chat: core.Chat, Workspace: core.Identity, People: core.IdentityParts.People, PublicURL: public,
			Wake: func() {
				select {
				case wake <- struct{}{}:
				default:
				}
			},
		})
		p := module.Provides{
			API:      api.PreviewsPart{PreviewsOperations: httpapi.NewHandlers(service)},
			Personal: httpapi.Personal,
		}
		if core.Identity != nil && core.Identity.Demo() {
			return p, nil
		}
		p.Ports.Previews = service
		p.Hears = map[module.CoreEvent]module.Hear{}
		for event, hear := range service.Hears() {
			p.Hears[module.CoreEvent(event)] = hear
		}
		if core.Background != nil {
			core.Background("link-previews", func(ctx context.Context) error { return service.Run(ctx, core.Logger, interval, wake) })
		}
		return p, nil
	}
}
