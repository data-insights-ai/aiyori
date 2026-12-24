// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the connectors module's composition root
// (docs/adr/0018-feature-modules.md): it builds the service in the api
// (the catalog, the connectors, the connections and their sign-ins,
// queueing imports) and the runtime with the importer of skills in the
// work role, and offers each to the modules that need it. Only the module
// list in internal/app imports it.
package wire

import (
	"context"
	"log/slog"
	"time"

	redisoauth "github.com/bds421/rho-kit/auth/oauth2/redis/v2"
	"github.com/bds421/rho-kit/auth/oauth2/v2"
	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/data/queue/riverqueue/v2/periodic"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/a2a"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/importing"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/jobs"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/mcp"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/postgres"
)

// Name is the module's name: its schema and fragment.
const Name = connectors.ModuleName

// sealPurpose binds sealed tokens to their use; they are sealed under
// the AI keys' pair (a remote server's) or SECRETS_KEK (a built-in
// connector's, which the api uses). It is the purpose the
// assistant module sealed them with before the connectors moved here, so
// the copied tokens open.
const sealPurpose = "assistant/connector-tokens/v1"

// signInPrefix keeps the pending sign-ins apart from the api's other keys.
const signInPrefix = "connectors:sign-in:"

// Module is the connectors module on its PostgreSQL store, with the
// pending sign-ins in Redis.
func Module() module.Module {
	return On(
		func(core module.Core) connectors.Store {
			return postgres.NewConnectors(core.Pool, core.Events)
		},
		func(core module.Core) oauth2.StateStore {
			return redisoauth.New(core.Redis, redisoauth.WithPrefix(signInPrefix)).States()
		})
}

// stores build the module's store and the pending sign-ins.
type stores struct {
	store  func(core module.Core) connectors.Store
	states func(core module.Core) oauth2.StateStore
}

// On is the module on the store and the sign-in states newStore and
// newStates build; wiretest passes in-memory ones.
func On(newStore func(core module.Core) connectors.Store, newStates func(core module.Core) oauth2.StateStore) module.Module {
	s := stores{store: newStore, states: newStates}
	return module.Module{
		Name:      Name,
		Schema:    &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights(), Sealed: sealed},
		Configure: func(*module.Env) module.Build { return s.buildAPI },
		Work:      func(*module.Env) module.WorkBuild { return s.buildWork },
	}
}

// buildAPI builds the service: it keeps pending sign-ins in Redis,
// exchanges their codes through the egress guard (ADR 0013), seals the
// tokens and queues imports, which the work role runs. The assistant
// module's scopes come through the core (module.Core.Skills), so does the
// google module's Google (module.Core.Builtins), whose catalog entry it
// writes once the api runs (PutEntries), and the meetings module takes
// its people's Google accounts and whether Google is set up from it.
func (s stores) buildAPI(core module.Core) (module.Provides, error) {
	queue := &jobs.Queue{}
	queue.Use(core.Insert)
	service := connectors.NewService(connectors.Ports{
		Store: s.store(core), Sealer: envelope.NewBox(core.AIKeys, sealPurpose), BuiltinTokens: builtinTokens(core), Secrets: secretsBox(core),
		Remote: mcp.New(core.Egress.Connectors()), States: s.states(core),
		TokenClient: oauth2.WithConnectorHTTPClient(core.Egress.Connectors()), Admins: core.Identity, Audit: core.Audit, Queue: queue,
		PublicURL: core.PublicURL, Demo: core.Identity != nil && core.Identity.Demo(), Logger: core.Logger,
		Scopes: connectors.Late(core.Skills), Builtins: core.Builtins,
	})
	if core.Background != nil {
		//always-on: it writes the built-in connectors' catalog entries once at start, no outside work
		core.Background("connector-entries", func(ctx context.Context) error {
			service.PutEntries(ctx)
			return nil
		})
		//always-on: it only deletes the module's own calls past their time, no outside work
		core.Background("connector-calls", func(ctx context.Context) error {
			return module.Every(ctx, purgeCallsEvery, func(ctx context.Context) {
				if err := service.PurgeCalls(ctx); err != nil && ctx.Err() == nil {
					core.Logger.LogAttrs(ctx, slog.LevelError, "purge connector calls", slog.Any("error", err))
				}
			})
		})
	}
	return module.Provides{
		API:      api.ConnectorsPart{ConnectorsOperations: httpapi.NewHandlers(service)},
		Status:   httpapi.Status,
		Detail:   httpapi.Detail,
		Personal: httpapi.Personal(service),
		// A removed connector's skills go with it: the assistant module
		// hears it (connectors.Removed). The meetings module hears whether
		// Google has its installation's app (connectors.InstallationAppChanged).
		// The workflows module hears that a step's call settled (connectors.CallSettled).
		Emits: map[module.CoreEvent]string{
			connectors.Removed: identity.ServerTopic, connectors.InstallationAppChanged: identity.ServerTopic, connectors.CallSettled: identity.ServerTopic,
		},
		// A disabled person's connections go at once, revoked.
		Hears: map[module.CoreEvent]module.Hear{module.CoreEvent(identity.AccountDisabled): service.AccountDisabled},
		// The built-in connectors' tools, which the modules that provide
		// them (module.Core.Builtins) answer in the api.
		AssistantTools: service.BuiltinTools(),
		Offers:         service,
	}, nil
}

// buildWork builds the runtime, which answers runs with the side's
// connection through the MCP and A2A clients, every request through the
// egress guard's connectors client, and the importer of skills on the
// module's queue, which tells screens through the work role's outbox. The
// importer stores into the assistant module's skills, which come through
// the core (module.Core.Skills).
func (s stores) buildWork(core module.Core) (module.Work, error) {
	store := s.store(core)
	client := core.Egress.Connectors()
	remote := mcp.New(client)
	runtime := connectors.NewRuntime(store, envelope.NewBox(core.AIKeys, sealPurpose), remote, a2a.New(client),
		oauth2.WithConnectorHTTPClient(client), nil)
	skills := connectors.Late(core.Skills)
	importer := importing.New(importing.Ports{
		Runtime: runtime, Scopes: skills, Skills: skills, Store: store, Remote: remote, Callers: core.Accounts(), Audit: core.Audit,
	})
	if core.Background != nil {
		// Binds the tokens sealed before their seal named their endpoints,
		// alongside the jobs, again until none is left; a token waiting for
		// it does not open meanwhile, so its run or job fails and is retried.
		core.Background("connector-seals", func(ctx context.Context) error {
			return module.Every(ctx, bindSealsEvery, func(ctx context.Context) {
				if err := runtime.BindSeals(ctx); err != nil && ctx.Err() == nil {
					core.Logger.LogAttrs(ctx, slog.LevelError, "bind connectors' seals", slog.Any("error", err))
				}
			})
		})
	}
	return module.Work{
		Register: func(r *periodic.Registry) {
			r.Queue(jobs.QueueName, 1)
			periodic.AddWorker(r, jobs.NewImportWorker(importer))
			periodic.AddWorker(r, jobs.NewRevokeWorker(runtime))
			r.Queue(jobs.CallQueueName, jobs.CallWorkers)
			periodic.AddWorker(r, jobs.NewCallWorker(runtime))
		},
		Use:    func(*river.Client[pgx.Tx]) {}, // it inserts no job
		Offers: runtime,
	}, nil
}

// appSealPurpose binds the built-in connectors' client secrets, people's
// own and the installation's, to their use.
const appSealPurpose = "connector-apps"

// sealed are the columns sealed with the core's keys: the connections' tokens
// (sealPurpose), a remote server's under the AI keys' pair and a built-in
// connector's under SECRETS_KEK, and the apps' client secrets
// (appSealPurpose).
var sealed = []module.Sealed{
	{Table: "connectors.connections", Column: "tokens", RowKey: "id", Key: module.AIKeysKey, Where: "NOT (" + builtinRows + ")"},
	{Table: "connectors.connections", Column: "tokens", RowKey: "id", Key: module.SecretsKey, Where: builtinRows},
	{Table: "connectors.apps", Column: "secret", RowKey: "id", Key: module.SecretsKey},
	{Table: "connectors.installation_apps", Column: "secret", RowKey: "server_id", Key: module.SecretsKey},
}

// builtinRows are the connections to a built-in connector.
const builtinRows = "server_id IN (SELECT id FROM connectors.servers WHERE kind = 'builtin')"

// secretsBox seals the client secrets of people's own apps and of the
// installation's under SECRETS_KEK; without it nobody signs in to a
// built-in connector.
func secretsBox(core module.Core) connectors.Sealer {
	if core.Secrets == nil {
		return nil
	}
	return envelope.NewBox(core.Secrets, appSealPurpose)
}

// builtinTokens seals and opens the built-in connectors' tokens under
// SECRETS_KEK: the api uses them itself, so they cannot be under the AI
// keys' pair, which it only seals with (docs/explanation/assistants.md#who-pays).
func builtinTokens(core module.Core) connectors.Sealer {
	if core.Secrets == nil {
		return nil
	}
	return envelope.NewBox(core.Secrets, sealPurpose)
}

// purgeCallsEvery is how often the calls past their time go.
const purgeCallsEvery = time.Hour

// bindSealsEvery is how often the work role looks for tokens a migration
// listed as sealed without their endpoints (Runtime.BindSeals): an empty
// list costs one query.
const bindSealsEvery = time.Minute
