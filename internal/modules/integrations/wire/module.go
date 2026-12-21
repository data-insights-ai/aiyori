// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the integrations module's composition root
// (docs/adr/0018-feature-modules.md): it builds the webhooks and the slash
// commands on their store, the egress client, identity's list of internal
// hosts, the secrets derived from INTEGRATION_KEY and the api's keyed
// limiter, hears chat's new messages and answers and runs the delivery
// worker and the round that pauses the webhooks of creators who lost
// their access. Only the module list in internal/app imports it.
package wire

import (
	"context"
	"time"

	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/runtime/v2/batchworker"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/slashcommands"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/internal/webhooks"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// Name is the module's name: its schema and fragment.
const Name = integrations.ModuleName

// limiterName is the api's keyed limiter of the messages each incoming
// webhook posts, configured in internal/app (60 a minute).
const limiterName = "webhooks"

// sealPurpose binds the sealed bearer tokens to their use.
const sealPurpose = "integrations/bearer-tokens/v1"

// sealed are the columns sealed under SECRETS_KEK, which rekey re-wraps
// after a rotation: the bearer tokens and the data of workflows' calls
// and webhooks.
var sealed = []module.Sealed{
	{Table: "integrations.integrations", Column: "bearer", RowKey: "id", Key: module.SecretsKey},
	{Table: "integrations.deliveries", Column: "body", RowKey: "id", Key: module.SecretsKey, Where: "body IS NOT NULL"},
	{Table: "integrations.deliveries", Column: "answer", RowKey: "id", Key: module.SecretsKey, Where: "answer IS NOT NULL"},
	{Table: "integrations.received", Column: "body", RowKey: "id", Key: module.SecretsKey},
}

// interval is how often the worker looks for deliveries it was not woken
// for (retries, expired leases).
const interval = 30 * time.Second

// pauseEvery is how often the webhooks of creators who lost their access
// are paused that no job paused (webhooks.PauseOrphaned).
const pauseEvery = 15 * time.Minute

// Module is the webhooks and slash commands, on the module's schema.
func Module() module.Module {
	return On(func(core module.Core) integrations.Store {
		return postgres.NewStore(core.Pool, core.Events)
	})
}

// On is the module on the store newStore builds; wiretest passes its
// in-memory one.
func On(newStore func(module.Core) integrations.Store) module.Module {
	return module.Module{
		Name:   Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights(), Sealed: sealed},
		// An incoming webhook posts at most 60 messages a minute.
		Limits:    []module.Limit{{Name: limiterName, Count: 60, Window: time.Minute}},
		Configure: func(*module.Env) module.Build { return builder(newStore) },
		// An external agent is invoked, and a member reached, only with the
		// log, grant and caps of invocations (ADR 0040).
		Needs: []string{invocations.ModuleName},
	}
}

func builder(newStore func(module.Core) integrations.Store) module.Build {
	return func(core module.Core) (module.Provides, error) {
		if core.SecretOf == nil || core.Secrets == nil || core.Egress == nil || core.Message == nil {
			return module.Provides{}, redact.Safe("integrations need INTEGRATION_KEY, SECRETS_KEK, the egress client and chat's messages")
		}
		limiter, err := core.LimiterOf(limiterName)
		if err != nil {
			return module.Provides{}, err
		}
		// The webhooks log their deliveries to agents and send envelopes
		// (ADR 0040).
		inv, err := module.Need[*invocations.Service](core, invocations.ModuleName)
		if err != nil {
			return module.Provides{}, err
		}
		var worker *batchworker.Worker
		opts := append(options(core, limiter, func() {
			if worker != nil {
				worker.Wake()
			}
		}), integrations.WithInvocations(inv))
		service, err := integrations.NewService(integrations.Deps{
			Store: newStore(core), Chat: chatsOf(core), Polls: core.ChatParts.Polls, Bodies: core.Chat, Accounts: core.IdentityParts.ServiceAccounts,
			Sender: core.Egress, Fetcher: core.Egress, Hosts: core.IdentityParts.Hosts, SecretOf: core.SecretOf,
			Sealer: envelope.NewBox(core.Secrets, sealPurpose), PublicURL: publicURL(core),
		}, opts...)
		if err != nil {
			return module.Provides{}, err
		}
		creators := creatorsOf(core)
		hooks := webhooks.NewService(service, creators, core.ChatParts.Changes)
		commands := slashcommands.NewService(service, hooks)
		worker = batchworker.New("webhook-deliveries", interval, hooks.Work, batchworker.WithLogger(core.Logger))
		if core.Background != nil {
			core.Background("webhook-deliveries", func(ctx context.Context) error { return worker.Start(ctx) })
		}
		if core.Background != nil && creators != nil {
			core.Background("webhook-pauses", module.Round(core.Logger, "webhook pauses round", pauseEvery, hooks.PauseOrphaned))
		}
		return module.Provides{
			API:    api.IntegrationsPart{IntegrationsOperations: httpapi.NewHandlers(service, hooks, commands, core.Message, core.Runtimes())},
			Status: httpapi.Status,
			Detail: httpapi.Detail,
			Hears:  hooks.Hears(),
			// The workflows module hears a webhook trigger's body and a call that
			// ended (ADR 0037, Consequences).
			Emits: map[module.CoreEvent]string{
				integrations.WebhookReceived: identity.ServerTopic, integrations.CallSettled: identity.ServerTopic,
			},
			Endpoint: httpapi.Endpoint(hooks, core.Message),
			Personal: httpapi.Personal(service),
			// The invocations module derives an agent's runtime from its
			// webhook (ADR 0040, Core.Webhooks).
			Webhooks: service,
			// The workflows module keeps its webhook triggers' tokens and its
			// calls here (ADR 0037, Consequences).
			Offers: service,
			// The menu lists them itself; provided, so a workflow's command
			// does not take a registered command's name.
			SlashCommands: commands.Registered(),
		}, nil
	}
}

// options are the service's settings from the core and its limiter: the
// audit log, the limiter, the other modules' commands, demo mode and the worker's wake.
func options(core module.Core, limiter module.Limiter, wake func()) []integrations.Option {
	opts := []integrations.Option{integrations.WithWake(wake)}
	if core.Audit != nil {
		opts = append(opts, integrations.WithAudit(core.Audit))
	}
	if limiter != nil {
		opts = append(opts, integrations.WithLimiter(limiter))
	}
	if core.SlashCommands != nil {
		opts = append(opts, integrations.WithCommandSources(core.SlashCommands))
	}
	if core.Identity != nil && core.Identity.Demo() {
		opts = append(opts, integrations.WithDemo())
	}
	return opts
}

func publicURL(core module.Core) string {
	if core.PublicURL == nil {
		return "" // none in a core of fakes
	}
	return core.PublicURL.String()
}

// creatorsOf is identity, which tells whose accounts are enabled; nil in
// a core without it, which then pauses webhooks only as it hears of a
// creator who lost access.
func creatorsOf(core module.Core) webhooks.Creators {
	if core.Identity == nil {
		return nil
	}
	return core.Identity
}
