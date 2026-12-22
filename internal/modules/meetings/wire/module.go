// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the meetings module's composition root
// (docs/adr/0018-feature-modules.md): it builds the meeting transcripts
// on their store, Zoom through the egress client's Meetings, Google Meet
// through the google module (google.Service.Send), rho-kit's
// OAuth Connector with its pending sign-ins in Redis, the sealers over
// SECRETS_KEK, and the import worker, and returns what the
// module provides to the core. Only the module list in internal/app
// imports it.
package wire

import (
	"context"
	"errors"
	"net/http"
	"time"

	redisoauth "github.com/bds421/rho-kit/auth/oauth2/redis/v2"
	"github.com/bds421/rho-kit/auth/oauth2/v2"
	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/runtime/v2/batchworker"
	"github.com/bds421/rho-kit/security/v2/jwtutil"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/calls"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/connections"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/feeds"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/google"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/google/push"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/grants"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/transcripts"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/zoom"
)

// Name is the module's name: its schema and fragment.
const Name = meetings.ModuleName

// The purposes the sealed secrets are bound to: the apps' client and
// webhook secrets under SECRETS_KEK, as sign-on's client secrets, and the
// feeds' OAuth tokens under SECRETS_KEK too, as the built-in connectors'
// tokens, since the api alone uses them (docs/explanation/assistants.md#who-pays). They
// keep the names they were sealed under, which the copied rows carry.
const (
	appSealPurpose   = "integrations/meeting-apps/v1"
	tokenSealPurpose = "integrations/meeting-tokens/v1"
)

// sealed are the columns sealed with the core's keys: the tools' apps
// (appSealPurpose) and the feeds' tokens (tokenSealPurpose), both under
// SECRETS_KEK: the api, which alone uses them, opens them.
var sealed = []module.Sealed{
	{Table: "meetings.apps", Column: "sealed", RowKey: "tool", Key: module.SecretsKey},
	{Table: "meetings.feeds", Column: "sealed", RowKey: "id", Key: module.SecretsKey},
}

// signInPrefix keeps the pending sign-ins apart from the api's other keys.
const signInPrefix = "meetings:sign-in:"

// interval is how often the worker looks for imports it was not woken for
// (retries, expired leases, tokens to renew).
const interval = 30 * time.Second

// Module is the meeting transcripts, on the module's schema and Redis.
func Module() module.Module {
	return On(
		func(core module.Core) meetings.Store { return postgres.NewStore(core.Pool, core.Events) },
		func(core module.Core) oauth2.StateStore {
			return redisoauth.New(core.Redis, redisoauth.WithPrefix(signInPrefix)).States()
		})
}

// On is the module on the store and the sign-in states newStore and
// newStates build; wiretest passes in-memory ones.
func On(newStore func(module.Core) meetings.Store, newStates func(module.Core) oauth2.StateStore) module.Module {
	return module.Module{
		Name:   Name,
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights(), Sealed: sealed},
		// The connectors module keeps the people's Google connections and
		// the installation's Google app, as Google is its built-in connector
		// (docs/explanation/connectors.md); the google module asks every sign-in for what calls
		// need.
		Needs:     []string{connectors.ModuleName, googleModule},
		Configure: func(*module.Env) module.Build { return builder(newStore, newStates) },
	}
}

// connectorOf is rho-kit's OAuth Connector for the feeds' sign-in at a
// tool, its pending sign-ins in newStates.
func connectorOf(core module.Core, newStates func(module.Core) oauth2.StateStore, client *http.Client) (*oauth2.Connector, error) {
	return oauth2.NewConnector(newStates(core), oauth2.WithConnectorStateTTL(feeds.SignInTTL),
		oauth2.WithConnectorRefreshAhead(grants.RefreshAhead), oauth2.WithConnectorHTTPClient(client))
}

// receiversOf are the receivers of the tools' events: each app tool's
// (Zoom), and Google's pushes with Google's keys for their tokens,
// refreshed while the api runs (until they are fetched, a push is refused
// and Pub/Sub delivers it again), for the event URL as their audience.
func receiversOf(service *meetings.Service, client *http.Client, t *transcripts.Service) (*jwtutil.Provider, httpapi.Receivers) {
	receivers := httpapi.Receivers{}
	for tool := range service.Tools {
		receivers[tool] = httpapi.AppEvents(t, tool)
	}
	keys := push.Keys(client, service.EventURL(meetings.ToolGoogle))
	receivers[meetings.ToolGoogle] = httpapi.Pushes(t, meetings.ToolGoogle, push.NewVerifier(keys), push.Router{google.TranscriptRoute(t.ReceiveCallTranscript)})
	return keys, receivers
}

func builder(newStore func(module.Core) meetings.Store, newStates func(module.Core) oauth2.StateStore) module.Build {
	return func(core module.Core) (module.Provides, error) {
		if core.Secrets == nil || core.Egress == nil {
			return module.Provides{}, redact.Safe("the meeting transcripts need SECRETS_KEK and the egress client")
		}
		kept, err := connectorsOf(core)
		if err != nil {
			return module.Provides{}, err
		}
		googleService, err := googleOf(core)
		if err != nil {
			return module.Provides{}, err
		}
		client := core.Egress.Meetings()
		connector, err := connectorOf(core, newStates, client)
		if err != nil {
			return module.Provides{}, err
		}
		var worker *batchworker.Worker
		googleClient := google.New(googleService)
		store := newStore(core)
		ports := portsOf(portSources{
			core: core, store: store, google: googleClient, client: client, connector: connector,
			wake: func() {
				if worker != nil {
					worker.Wake()
				}
			},
		})
		ports.Connections, ports.CallApps = googleConnections{kept}, callApps{kept}
		service := meetings.NewService(ports)
		googleService.AskAlso(func(ctx context.Context, installation bool) ([]string, error) {
			return service.CallScopes(ctx, meetings.ToolGoogle, installation)
		})
		feedParts := feeds.NewService(service)
		connParts := connections.NewService(service)
		callParts := calls.NewService(service, connParts)
		transcriptParts := transcripts.NewService(service, feedParts, connParts)
		work := func(ctx context.Context) error {
			return errors.Join(transcriptParts.Work(ctx), callParts.FollowCalls(ctx))
		}
		keys, receivers := receiversOf(service, client, transcriptParts)
		worker = batchworker.New("meeting-imports", interval, module.Gated(work), batchworker.WithLogger(core.Logger))
		startBackground(core, worker, keys)
		return module.Provides{
			API: api.MeetingsPart{MeetingsOperations: httpapi.NewHandlers(httpapi.Parts{
				Apps: service, Feeds: feedParts, Transcripts: transcriptParts, Calls: callParts, Connections: connParts,
			})},
			Status:        httpapi.Status,
			Detail:        httpapi.Detail,
			Endpoint:      httpapi.Endpoint(receivers),
			Personal:      httpapi.Personal(feedParts, connParts),
			SlashCommands: calls.NewCommands(callParts),
			Hears:         map[module.CoreEvent]module.Hear{connectors.InstallationAppChanged: appChanged(service)},
			// The accounts feeds and calls post as are system accounts, no agents.
			Systems: store,
		}, nil
	}
}

// startBackground runs the import worker and the refresh of Google's push
// keys until the api stops; a core of fakes runs none.
func startBackground(core module.Core, worker *batchworker.Worker, keys *jwtutil.Provider) {
	if core.Background == nil {
		return
	}
	core.Background("meeting-imports", func(ctx context.Context) error { return worker.Start(ctx) })
	//always-on: it refreshes Google's public keys only, harmless while meetings is off
	core.Background("google-push-keys", keys.Run)
}

// portSources are what the service's ports are built from: the core, the
// module's store, Google's client, the HTTP client to Zoom, the OAuth
// connector, and wake, which starts the worker's round.
type portSources struct {
	core      module.Core
	store     meetings.Store
	google    *google.Client
	client    *http.Client
	connector *oauth2.Connector
	wake      func()
}

// portsOf are the service's ports: Zoom, Google with its calendars and
// Drive, the core's parts and the sealers.
func portsOf(in portSources) meetings.Ports {
	core, googleClient := in.core, in.google
	public := "" // none in a core of fakes
	if core.PublicURL != nil {
		public = core.PublicURL.String()
	}
	return meetings.Ports{
		Store: in.store, Chat: chatsOf(core), Accounts: core.IdentityParts.ServiceAccounts, Audit: core.Audit, Logger: core.Logger,
		Tools:     map[meetings.Tool]meetings.Client{meetings.ToolZoom: zoom.New(in.client)},
		Providers: map[meetings.Tool]meetings.Provider{meetings.ToolGoogle: googleClient},
		Secrets:   envelope.NewBox(core.Secrets, appSealPurpose), Tokens: envelope.NewBox(core.Secrets, tokenSealPurpose),
		Kinds: core.Identity, Principals: core.Identity, OAuth: in.connector, PublicURL: public,
		Demo: core.Identity != nil && core.Identity.Demo(),
		Wake: in.wake,
	}
}
