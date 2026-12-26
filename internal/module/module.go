// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package module is the contract between the core and the feature modules
// (docs/adr/0018-feature-modules.md): the slots a module fills, as one
// explicit struct the compiler checks. It holds no infrastructure, which
// comes from rho-kit, and no implementation of a slot: the core asks every
// registered module through these types, and internal/app registers them.
package module

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/crypto/v2/envelope"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage"
	"github.com/jackc/pgx/v5"
	goredis "github.com/redis/go-redis/v9"
	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	chatparts "github.com/data-insights-ai/aiyori/internal/chat/parts"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Module is one feature's registration, the line it adds to the list.
type Module struct {
	// Name is the module's schema, its contract fragment
	// api/modules/<Name>.yaml and the prefix of its settings.
	Name string
	// Schema is nil for a module that owns no table.
	Schema *Schema
	// Configure reads the module's settings, collecting their errors in
	// env, and returns how the module is built in the api once the core is.
	Configure func(env *Env) Build
	// Work reads the settings of what the module runs in the work role and
	// returns how that is built; nil for a module without work there.
	Work     func(env *Env) WorkBuild
	JobKinds JobKinds // those of its Provides.Jobs
	// Commands are the roles of the binary the module adds (aiyori
	// <Command.Name>), run outside the api and the work role.
	Commands []Command
	// Needs names the modules it calls through their root packages:
	// BuildAll refuses the module when one is not listed, builds those
	// first and hands their Offers to its build (Core.Needed).
	Needs []string
	// Limits are the keyed limiters the module asks the core for by name
	// (Core.LimiterOf). The api registers them before it builds the
	// modules, counting in Redis, so each holds for all replicas.
	Limits []Limit
	// MCPTools are its assistant tools as the MCP server offers them, which
	// it declares before it is built, so llms.txt and the documentation
	// list them too (Core.MCPTools).
	MCPTools []MCPTool
	// Switches are the parts of its outside work an admin may switch off
	// alone at runtime, beside the whole module (Part, Core.On): the
	// assistant's runs, say, while a model provider is down.
	Switches []string
	// AlwaysOn is a module nobody may switch off: losing what it keeps (a
	// legal hold, an encrypted conversation's members) is worse.
	AlwaysOn bool
}

// Build builds a module on the core the api runs.
type Build func(core Core) (Provides, error)

// Schema is a module's own PostgreSQL schema.
type Schema struct {
	// Migrations are its goose migrations, versioned in
	// public.<name>_migrations.
	Migrations fs.FS
	// Rights holds its part of what each login may do, named as the
	// core's lists (rights.txt for the api's login, rights-work.txt for
	// the work role's); the rights test compares each login with the
	// union.
	Rights fs.FS
	// Sealed are its columns that hold values sealed with Core.AIKeys or
	// Core.Secrets, which `aiyori rekey` re-wraps after a rotation; one
	// left out stays under the old key and is lost with it.
	Sealed []Sealed
}

// Sealed is a column of rho-kit envelope values sealed with one of the
// core's key-encryption keys. The api's login may read and update it.
type Sealed struct {
	// Table is schema-qualified ("gifs.settings").
	Table, Column string
	// RowKey is a unique, non-null column of Table, its primary key: rekey
	// reads the column in its order and replaces each value in its row.
	RowKey string
	Key    SealingKey
	// Where, if set, limits the column to the rows its key seals, as a
	// condition in SQL, where a column's rows are under different keys
	// (rho-kit pgcolumn.Spec.Where); the module's own text.
	Where string
}

// SealingKey names a key-encryption key of the core by its setting.
type SealingKey string

// The core's key-encryption keys: Core.Secrets and Core.AIKeys.
const (
	SecretsKey SealingKey = "SECRETS_KEK"
	AIKeysKey  SealingKey = "AI_KEYS_PRIVATE_KEY"
)

// Core is what the core hands a module to build on, in the api and, for
// its work, in the work role.
type Core struct {
	Pool *pgxbackend.Pool
	// Events writes realtime and notify messages in a transaction and
	// wakes the relay after the commit (in the work role, the commit does).
	// A message on a conversation's own topic (chat.ChannelTopic) takes the
	// conversation's next position and holds its head until the commit
	// (ADR 0032): a module tells a conversation as the last thing of a
	// short transaction, and one conversation per transaction.
	Events *outbox.Writer
	// Blobs is the blob store: in the api encrypted, which only it may open.
	Blobs  storage.Storage
	Logger *slog.Logger
	// PreviewClient is the role's egress client for link previews' pages
	// (egress.Client.Previews): public https only (docs/adr/0013-egress.md).
	PreviewClient *http.Client
	// Background runs a task until the role stops; one that fails stops it.
	Background func(name string, task func(context.Context) error)
	// Redis is the role's Redis.
	Redis goredis.UniversalClient
	// Insert enqueues jobs that another role works: the api's River client,
	// which only inserts; nil in the work role, whose client a module gets
	// with Work.Use.
	Insert *river.Client[pgx.Tx]
	// Egress makes the role's outside HTTP calls (docs/adr/0013-egress.md).
	Egress *egress.Client
	// PublicURL is the workspace's address (PUBLIC_URL).
	PublicURL *url.URL
	// RunRetention is how long an assistant run and a rating name who asked
	// or rated (ASSISTANT_RUN_RETENTION): compliance's fixed period, which
	// the privacy page reports, applied by the module that keeps them.
	RunRetention time.Duration
	// AIKeys seals the AI providers' keys and the remote connectors' tokens:
	// in the api with the AI keys' public key, which opens nothing; in the
	// work role with the private key, which opens them (docs/explanation/assistants.md#who-pays).
	AIKeys envelope.KEK
	// Secrets seals the secrets admins configure (SECRETS_KEK): a GIF
	// provider's key, a meeting tool's app, a shared channel's secret; nil
	// in the work role.
	Secrets envelope.KEK
	// SecretOf derives a signing secret from INTEGRATION_KEY and a salt
	// (egress.SecretOf), so a module keeps the salt and never the secret
	// or the key; nil in the work role.
	SecretOf func(salt []byte) string
	// Limiter is the api's keyed rate limiter of that name, configured
	// in internal/app (rho-kit app/ratelimit); nil when it has none.
	Limiter func(name string) Limiter
	// WorkTLS is the work role's own certificate as a client of the api's
	// internal port (docs/adr/0004-internal-mtls.md); nil in the api.
	WorkTLS  *tls.Config
	Identity *identity.Service
	Chat     *chat.Service
	// IdentityParts and ChatParts are the services of the cores' parts
	// (internal/identity/<part>, internal/chat/<part>).
	IdentityParts IdentityParts
	ChatParts     ChatParts
	Audit         *audit.Service
	Notify        *notify.Service
	// NotifyParts are the services of notify's parts (internal/notify/<part>).
	NotifyParts NotifyParts
	// SignIns answers a sign-in a module starts (a demo visit) as
	// identity's own handlers do; identity's adapter implements it.
	SignIns SignIns
	// NotificationSettings answers with the caller's notification settings as
	// notify's own handlers do (getNotificationSettings), for a module's
	// operation that changes a part of them; notify's adapter implements it.
	NotificationSettings func(ctx context.Context) (api.NotificationSettings, error)
	// Message shows a message as chat's own handlers do (api.Message), for
	// a module's operation that answers with one it posted; chat's adapter
	// implements it.
	Message func(context.Context, chat.MessageView) api.Message
	// InviteResult shows an invitation's outcome as identity's own handlers
	// do (createInvites), for a module's operation that invites guests; the
	// error, one that is no refusal, is for its log. Identity's adapter
	// implements it.
	InviteResult func(context.Context, invitations.InviteResult) (api.InviteResult, error)
	// SlashCommands are the other modules' slash command sources
	// (Provides.SlashCommands), for the integrations module's menu; bound
	// late like EraseVisitor, as every module is built by then.
	SlashCommands func() []SlashCommands
	// AssistantTools are the other modules' assistant tools
	// (Provides.AssistantTools), for the assistant module's internal route
	// that its work role calls; bound late as SlashCommands.
	AssistantTools func() []AssistantTools
	// RunCosts tells what the assistant runs of workflow runs cost, each
	// workflow run's summed (the assistant module's Provides.RunCosts),
	// for the workflows module, which so needs no edge to the assistant
	// module; bound late as SlashCommands, none while that module is off.
	RunCosts RunCosts
	// Trust is the trust policy (Provides.Trust), bound late as RunCosts.
	Trust Trust
	// Upkeep runs a channel's upkeep (Provides.Upkeep), bound late as
	// RunCosts.
	Upkeep Upkeep
	// Copies: the agents' event rules and tasks the upgrade copies into
	// workflows (Provides.Copies), bound late even while switched off.
	Copies Copies
	// Agents are the hosted agents (the assistant module's Provides.Agents)
	// for the invocations module's /agents; bound late as RunCosts, none
	// while that module is not built or switched off.
	Agents Agents
	// Webhooks are the accounts' webhooks (the integrations module's
	// Provides.Webhooks), from which the invocations module derives an
	// agent's runtime; bound late as RunCosts, none while that module is
	// not built. Read while it is switched off too: a mention of an
	// external agent is then refused as agentUnreachable rather than
	// skipped (docs/explanation/agents.md, "Ownership").
	Webhooks Webhooks
	// Systems are the meetings module's feed accounts (Provides.Systems),
	// no agents (ADR 0040, kind system); bound late as Webhooks.
	Systems Systems
	// Skills are the assistant module's skills (Provides.Skills in the
	// api, Work.Skills in the work role), in whose scopes the connectors
	// module manages its connectors and into which it imports; bound late
	// as SlashCommands, nil while that module is not built.
	Skills func() Skills
	// Builtins are the built-in connectors the modules provide
	// (Provides.Builtins), for the connectors module's catalog and tools;
	// bound late as SlashCommands, whatever the providing module's switch
	// says.
	Builtins func() []Builtin
	// Held are what the modules keep of held conversations outside their
	// messages (Provides.Held), for the holds module's exports; bound late
	// as SlashCommands, whatever the providing module's switch says, as a
	// hold keeps what a switched-off module wrote.
	Held func() []Held
	// LiveBlocks are the kinds of live block of the core and every module
	// (Provides.LiveBlocks), for the documents module; bound late as
	// SlashCommands, a switched-off module's too, as documents hold them.
	LiveBlocks func() []OfferedLiveBlock
	// MCPTools are every module's MCP tools (Module.MCPTools), for the
	// mcp module's endpoint.
	MCPTools []MCPTool
	// EraseVisitor is compliance's erasure of a demo visitor whose visit
	// ended. Compliance is built after the modules, whose parts it asks,
	// so the api binds it late: it is set before the api serves, and a
	// module calls it only from a background task or a request, which start
	// after that.
	EraseVisitor func(ctx context.Context, person uuid.UUID) error
	// Switches say whether an admin lets a module or a part of it take work
	// now (Core.On); the api refuses a switched-off module's operations,
	// the roles hold back its jobs, its Background tasks run only while it
	// is on, and a module asks for its parts itself.
	Switches Switches
	// Needed are the Offers of the modules this one Needs, by name; BuildAll
	// sets it for each module's build.
	Needed map[string]any
}

// ChatParts are the services of chat's parts, which a module calls as it
// calls chat.
type ChatParts = chatparts.Parts

// Provides is everything a module fills; a slot it does not use stays zero.
type Provides struct {
	// API answers the operations of the module's contract fragment.
	API api.Part
	// Status maps the module's errors to an HTTP status; Detail tells
	// whether an error's text may reach the client.
	Status func(error) (int, bool)
	Detail func(error) bool
	// Types are the problem types of the module's errors a client acts on
	// in a way of their own (a taken name, a stale version): no core type
	// and none another module declares, unless modules share it
	// (api.SharedProblemTypes). Type names one of them for an error of
	// the module, with the status Status gives it; the others get the
	// general type of their status.
	Types []api.ProblemType
	Type  func(error) (api.ProblemType, bool)
	// Jobs are the River queues the api works for the module.
	Jobs []Jobs
	// Ports are its implementations of ports a core service defines and
	// calls; internal/app hands each to its service's setter.
	Ports Ports
	// Personal is the module's part of a person's data. Every module
	// declares it, as None or with Export and Erase, so no part is left
	// out by mistake.
	Personal Personal
	// SlashCommands are the module's slash commands: integrations asks
	// every module's source after its own.
	SlashCommands SlashCommands
	// AssistantTools are the module's tools for the built-in assistants,
	// which the assistant module lists and calls (Core.AssistantTools).
	AssistantTools AssistantTools
	// Hears are the outbox events the module reacts to, the core's
	// (CoreEvents) or a module's (Emits), each with its handler (Hear).
	Hears map[CoreEvent]Hear
	// Emits are the module's own outbox events that a module may hear,
	// each by the kind of topic of its one canonical copy, as CoreEvents
	// lists the core's.
	Emits map[CoreEvent]string
	// Endpoint answers its routes outside the contract (x-endpoints): for
	// API keys, signed by their sender, or on the internal port; nil for none.
	Endpoint *Endpoint
	// RunCosts and Trust: the assistant runs' costs and the trust policy
	// (assistant), for Core.RunCosts and Core.Trust.
	RunCosts RunCosts
	Trust    Trust
	// Upkeep: the runs of a channel's upkeep (assistant), for Core.Upkeep.
	Upkeep Upkeep
	// Copies: the rules and tasks to copy (assistant), for Core.Copies.
	Copies Copies
	// Agents: the hosted agents (assistant), for Core.Agents.
	Agents Agents
	// Webhooks: the accounts' webhooks (integrations), for Core.Webhooks.
	Webhooks Webhooks
	// Systems: its system accounts (meetings), for Core.Systems.
	Systems Systems
	// Skills are the skills (assistant module), which Core.Skills hands
	// the connectors module.
	Skills Skills
	// Proposals are what the module keeps waiting for a person's yes,
	// which notify lists and hands the decisions back (listProposals).
	Proposals waiting.Source
	// Texts are what chat's search finds outside messages; see Work.Texts.
	Texts search.Texts
	// Held is what it keeps of held conversations (memory's record),
	// which Core.Held hands the holds module.
	Held Held
	// LiveBlocks are the kinds of live block it brings to documents, which
	// Core.LiveBlocks hands the documents module.
	LiveBlocks []LiveBlock
	// Builtins are its built-in connectors (google module), which
	// Core.Builtins hands the connectors module.
	Builtins []Builtin
	// Offers is the service the modules that need this one call, of a type
	// of its root package; their wire asserts that type and fails without it.
	Offers any
}

// Built is a module and what it provides.
type Built struct {
	Module
	Provides
}

// Heard are the events a module may hear: the core's and those the
// built modules emit, each by the kind of topic of its canonical copy.
func Heard(built []Built) map[CoreEvent]string {
	out := CoreEvents()
	for _, b := range built {
		maps.Copy(out, b.Emits)
	}
	return out
}

// check reports what a built module leaves out that the core relies on;
// known are the events it may hear (Heard).
func (b Built) check(known map[CoreEvent]string) error {
	var errs []error
	if b.Name == "" {
		errs = append(errs, errors.New("a module has no name"))
	}
	for name := range b.Hears {
		if known[name] == "" {
			errs = append(errs, fmt.Errorf("module %s hears %q, which neither the core nor a module emits with one canonical copy", b.Name, name))
		}
	}
	for name := range b.Emits {
		if _, core := CoreEvents()[name]; core {
			errs = append(errs, fmt.Errorf("module %s emits %q, a core event", b.Name, name))
		}
	}
	if problem := b.Personal.problem(); problem != "" {
		errs = append(errs, fmt.Errorf("module %s: %s", b.Name, problem))
	}
	if e := b.Endpoint; e != nil && (e.Name == "" || e.Serve == nil) {
		errs = append(errs, fmt.Errorf("module %s: its endpoint needs a Name and Serve", b.Name))
	}
	for _, j := range b.Jobs {
		if !j.complete() || b.JobKinds == nil {
			errs = append(errs, fmt.Errorf("module %s: queue %q needs workers, Register, Use and the module's JobKinds", b.Name, j.Queue))
		}
	}
	return errors.Join(errs...)
}
