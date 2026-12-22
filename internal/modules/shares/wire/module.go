// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the shares module's composition root
// (docs/adr/0018-feature-modules.md): it builds the shared channels on
// their store, the egress client, the sealer over SECRETS_KEK, the secrets
// derived from INTEGRATION_KEY and the api's keyed limiter, hears chat's
// message events and runs the delivery worker. Only the module list in
// internal/app imports it.
package wire

import (
	"context"
	"time"

	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/runtime/v2/batchworker"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"
	"github.com/data-insights-ai/aiyori/internal/modules/shares/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/shares/internal/postgres"
)

// Name is the module's name: its schema and fragment.
const Name = shares.ModuleName

// sealPurpose binds the secret of a share this side connected to its use
// under SECRETS_KEK; it keeps the name the copied rows were sealed under.
const sealPurpose = "integrations/share-secrets/v1"

// limiterName is the api's keyed limiter of the events each share
// receives, configured in internal/app (600 a minute).
const limiterName = "channel-shares"

// interval is how often the worker looks for deliveries it was not woken
// for (retries, expired leases).
const interval = 30 * time.Second

// Module is the shared channels, on the module's schema.
func Module() module.Module {
	return On(func(core module.Core) shares.Store { return postgres.NewStore(core.Pool, core.Events) })
}

// On is the module on the store newStore builds; wiretest passes its
// in-memory one.
func On(newStore func(module.Core) shares.Store) module.Module {
	return module.Module{
		Name: Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights(),
			Sealed: []module.Sealed{{Table: "shares.shares", Column: "sealed_secret", RowKey: "id", Key: module.SecretsKey}}},
		// A shared channel receives at most 600 events a minute from its other
		// side (docs/explanation/shared-channels.md).
		Limits:    []module.Limit{{Name: limiterName, Count: 600, Window: time.Minute}},
		Configure: func(*module.Env) module.Build { return builder(newStore) },
	}
}

func builder(newStore func(module.Core) shares.Store) module.Build {
	return func(core module.Core) (module.Provides, error) {
		if core.Secrets == nil || core.SecretOf == nil || core.Egress == nil {
			return module.Provides{}, redact.Safe("shared channels need SECRETS_KEK, INTEGRATION_KEY and the egress client")
		}
		public := "" // none in a core of fakes
		if core.PublicURL != nil {
			public = core.PublicURL.String()
		}
		limiter, err := core.LimiterOf(limiterName)
		if err != nil {
			return module.Provides{}, err
		}
		var worker *batchworker.Worker
		service := shares.NewService(shares.Ports{
			Store: newStore(core), Chat: chatsOf(core), Bodies: core.Chat, Accounts: core.IdentityParts.ServiceAccounts, People: core.IdentityParts.People,
			Groups: core.Chat, Workspace: core.Identity, Sender: core.Egress, Authors: core.IdentityParts.People,
			Sealer: envelope.NewBox(core.Secrets, sealPurpose), SecretOf: core.SecretOf, Limiter: limiter, Audit: core.Audit,
			PublicURL: public, Demo: core.Identity != nil && core.Identity.Demo(),
			Wake: func() {
				if worker != nil {
					worker.Wake()
				}
			},
		})
		worker = batchworker.New("share-deliveries", interval, service.Work, batchworker.WithLogger(core.Logger))
		if core.Background != nil {
			core.Background("share-deliveries", func(ctx context.Context) error { return worker.Start(ctx) })
		}
		return module.Provides{
			API:      api.SharesPart{SharesOperations: httpapi.NewHandlers(service)},
			Status:   httpapi.Status,
			Detail:   httpapi.Detail,
			Hears:    service.Hears(),
			Endpoint: httpapi.Endpoint(service),
			Personal: httpapi.Personal(service),
		}, nil
	}
}
