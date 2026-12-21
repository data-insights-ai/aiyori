// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the invocations module's composition root
// (docs/adr/0018-feature-modules.md): it builds the service on its store,
// chat's legal holds and identity's owners of agents, and returns its
// personal data. Only the module list in internal/app imports it.
package wire

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/crypto/v2/envelope"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	peoplepkg "github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/httpapi"
	oneagent "github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/httpapi/agents"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/limits"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/personal"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/roster"
)

// Name is the module's name: its schema and fragment.
const Name = invocations.ModuleName

// lapseEvery is how often open external calls are checked for a handle
// that ended or expired; a minute past its end at most.
const lapseEvery = time.Minute

// integrationsName is the module whose switch ends every external
// agent's handles.
const integrationsName = "integrations"

// cursorPurpose binds the list of every agent's page cursors to their use
// under SECRETS_KEK; a rotation only makes an open page start over.
const cursorPurpose = "aiyori/agents-cursor"

// Store builds the module's store on the core; wiretest passes an
// in-memory one.
type Store func(core module.Core) invocations.Store

// Module is the invocation log and what agents may read, in the module's
// schema.
func Module() module.Module {
	return On(func(core module.Core) invocations.Store { return postgres.NewStore(core.Pool, core.Events) })
}

// On is the module on a store.
func On(store Store) module.Module {
	return module.Module{
		Name: Name,
		// It holds the log, the grants and the consent every agent call
		// needs: without it no call of an agent could be checked, capped
		// or logged, and stopping it would decide that for three modules
		// at once (docs/explanation/agents.md, "Ownership").
		AlwaysOn: true,
		// The caps of every runtime (docs/explanation/agents.md, "Cost"), sized before the
		// settings are read with the module's: Configure reports a bad one.
		Limits: limits.Declared(&module.Env{}),
		Schema: &module.Schema{Migrations: postgres.Migrations(), Rights: postgres.Rights()},
		Configure: func(env *module.Env) module.Build {
			// Unset, it follows ASSISTANT_RUN_RETENTION, which the core
			// hands the build.
			retention := env.Duration("AGENT_INVOCATION_RETENTION", 0)
			sizes := limits.SizesOf(env)
			return func(core module.Core) (module.Provides, error) { return build(core, store, retention, sizes) }
		},
		// The work role opens and closes answers too (wakes, observers, a
		// run's close), and reads as the agent: chat asks the port there. A
		// wake of an agent that is no member counts against the caps there,
		// in the limiters the api counts in (limits.Declared, Work).
		Work: func(*module.Env) module.WorkBuild {
			return func(core module.Core) (module.Work, error) {
				caps, err := capsOf(core)
				if err != nil {
					return module.Work{}, err
				}
				ports := invocations.Ports{Store: store(core), Caps: caps}
				conversations(core, &ports)
				svc := invocations.NewService(ports)
				// The assistant's work adds a run's cost (Service.Spent).
				return module.Work{Ports: module.Ports{Invocations: invocations.NewChat(svc, core.On)}, Offers: svc}, nil
			}
		},
	}
}

func build(core module.Core, store Store, retention time.Duration, sizes invocations.CapSizes) (module.Provides, error) {
	if retention <= 0 {
		retention = core.RunRetention
	}
	if retention <= 0 {
		return module.Provides{}, redact.Safe("invocations: neither AGENT_INVOCATION_RETENTION nor the core's run retention is set")
	}
	// A nil pointer in an interface is no nil interface: owners asks only
	// what the core has.
	var o owners
	if core.Identity != nil && core.IdentityParts.ServiceAccounts != nil {
		o = owners{core.Identity, core.IdentityParts.ServiceAccounts}
	}
	caps, err := capsOf(core)
	if err != nil {
		return module.Provides{}, err
	}
	// Integrations' webhooks, bound late by the api's core; the work role
	// reads none, so there every service account is none.
	ports := invocations.Ports{Store: store(core), Owners: o, Caps: caps, CapSizes: sizes, Webhooks: core.Webhooks, Systems: core.Systems}
	conversations(core, &ports)
	if core.ChatParts.Records != nil {
		ports.Holds = core.ChatParts.Records.HeldScope
	}
	if core.IdentityParts.Records != nil {
		ports.Erasures = core.IdentityParts.Records
	}
	ports.Demo = core.Identity != nil && core.Identity.Demo()
	svc := invocations.NewService(ports)
	if core.Background != nil {
		// The handles' ends: an external reply still open when its handle
		// ended or expired fails as timedOut, and every handle ends while
		// integrations is switched off (ADR 0040). Each replica's round is
		// the same idempotent update.
		core.Background("invocation-lapses", module.Round(core.Logger, "invocation lapses round", lapseEvery,
			func(ctx context.Context) (int, error) { return 0, svc.Sweep(ctx, core.On(integrationsName)) }))
		//always-on: it watches another module's switch, and this module has none.
		core.Background("invocation-integrations-off", integrationsOff(core, svc))
	}
	list := roster.New(sources(core, svc), envelope.NewBox(core.Secrets, cursorPurpose))
	return module.Provides{
		API:    api.InvocationsPart{InvocationsOperations: httpapi.NewHandlers(svc, list, oneAgent(core, svc, list), core.Runtimes())},
		Status: httpapi.Status, Detail: httpapi.Detail,
		Hears:    hears(svc),
		Personal: personal.Part(svc, retention),
		Ports:    module.Ports{Invocations: invocations.NewChat(svc, core.On), Runtimes: svc},
		// Integrations' webhooks log their deliveries here, the assistant's
		// work its runs' costs.
		Offers: svc,
	}, nil
}

// sources are the old operations' services the list of every agent
// composes: the assistant module's (module.Core.Agents, none while it is
// switched off) and identity's. A core without identity's parts (a
// test's) lists no service account.
func sources(core module.Core, svc *invocations.Service) roster.Sources {
	src := roster.Sources{
		Assistants: core.Agents,
		Own:        func(context.Context) ([]identity.User, error) { return nil, nil },
		Every:      func(context.Context, string, int) ([]identity.User, string, error) { return nil, "", nil },
		Account:    func(context.Context, uuid.UUID) (identity.User, error) { return identity.User{}, identity.ErrNotFound },
		Describe:   svc.DescribeServices,
	}
	if accounts := core.IdentityParts.ServiceAccounts; accounts != nil {
		src.Own = accounts.MyServiceAccounts
	}
	if people := core.IdentityParts.People; people != nil {
		src.Every = func(ctx context.Context, cursor string, limit int) ([]identity.User, string, error) {
			page, err := people.Users(ctx, peoplepkg.UserQuery{Kinds: []identity.Kind{identity.KindService}, Cursor: cursor, Limit: limit})
			return page.Items, page.Next, err
		}
		src.Account = people.User
	}
	return src
}

// owners is identity as the module asks it: a person's own service
// accounts and assistants.
type owners struct {
	services interface {
		ServiceAccountsOwnedBy(ctx context.Context, ownerID uuid.UUID) ([]uuid.UUID, error)
	}
	assistants interface {
		AssistantAccounts(ctx context.Context) ([]identity.User, error)
	}
}

func (o owners) AgentsOwnedBy(ctx context.Context, person uuid.UUID) ([]uuid.UUID, error) {
	if o.services == nil || o.assistants == nil {
		return nil, errors.New("invocations: built without identity")
	}
	out, err := o.services.ServiceAccountsOwnedBy(ctx, person)
	if err != nil {
		return nil, err
	}
	assistants, err := o.assistants.AssistantAccounts(ctx)
	for _, u := range assistants {
		if u.OwnerID != nil && *u.OwnerID == person {
			out = append(out, u.ID)
		}
	}
	return out, err
}

// capsOf are the core's limiters of the caps; none in a core without
// limiters (a test's).
func capsOf(core module.Core) (invocations.Caps, error) {
	var caps invocations.Caps
	for _, c := range []struct {
		name string
		to   *limits.Limiter
	}{{limits.PerAskerLimiter, &caps.PerAsker}, {limits.PerChannelLimiter, &caps.PerChannel}} {
		l, err := core.LimiterOf(c.name)
		if err != nil {
			return invocations.Caps{}, err
		}
		if l != nil { // a nil module.Limiter would be a limiter that is set
			*c.to = l
		}
	}
	return caps, nil
}

// conversations are what the service asks of a conversation and an agent
// that is no member there: chat's members, identity's people and service
// accounts, in the api and the work role alike. A core without them (a
// test's) leaves them out, and an invocation without membership fails.
func conversations(core module.Core, p *invocations.Ports) {
	if core.Chat != nil {
		p.Members, p.Channels, p.Lines = core.Chat, core.Chat, core.Chat
	}
	if core.Identity != nil {
		p.People, p.Accounts = core.Identity, core.Identity
	}
	if core.IdentityParts.ServiceAccounts != nil {
		p.Agents = agents{core.IdentityParts.ServiceAccounts}
	}
}

// agents is identity's service accounts as the module asks them.
type agents struct {
	accounts interface {
		ServiceAccounts(ctx context.Context, ids []uuid.UUID) ([]identity.User, error)
	}
}

// AgentsOf implements invocations.Agents: a workflow's account, which
// identity does not give as a service account, is left out and so none.
func (a agents) AgentsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]invocations.Agent, error) {
	us, err := a.accounts.ServiceAccounts(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]invocations.Agent, len(us))
	for _, u := range us {
		agent := invocations.Agent{Kind: u.Kind, Provisioning: u.Provisions != nil, Owner: invocations.Nobody}
		if u.OwnerID != nil {
			agent.Owner = *u.OwnerID
		}
		out[u.ID] = agent
	}
	return out, nil
}

// oneAgent is the agent as one thing (ADR 0040): createAgent and the
// operations on one agent, through the assistant module's hosted agents
// (module.Core.Agents, refused while it is switched off) and identity's
// service accounts and accounts. A core without identity's parts (a
// test's) makes no external agent.
func oneAgent(core module.Core, svc *invocations.Service, list *roster.Service) *oneagent.Service {
	p := oneagent.Ports{Roster: list, Hosted: core.Agents, Grants: svc}
	if accounts := core.IdentityParts.ServiceAccounts; accounts != nil {
		p.Accounts = accounts
	}
	if users := core.IdentityParts.Accounts; users != nil {
		p.Users = users
	}
	return oneagent.New(p)
}
