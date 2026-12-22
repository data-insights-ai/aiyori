// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runtime

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Agents tell what the runtimes of service accounts are derived from
// and who owns them (identity), for a list of users in one read: an id
// that is no service account, or a keyless one, is left out, and its
// zero Agent is none.
type Agents interface {
	AgentsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Agent, error)
}

// Envelopes are the owners' opt-ins of the agents that have one, in one
// read for a list of users.
type Envelopes interface {
	EnvelopesOf(ctx context.Context, agents []uuid.UUID) ([]Envelope, error)
}

// Systems tell which accounts a module runs for a connection of the
// workspace (module.Systems, the meetings module's feeds), in one read.
type Systems interface {
	SystemAccountsAmong(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Ports are what describing an agent reads: identity's service accounts,
// integrations' webhooks, the owners' opt-ins and the system accounts.
// Without Agents or Webhooks every service account is an agent of
// runtime none; without Systems none is a system account.
type Ports struct {
	Agents    Agents
	Webhooks  module.Webhooks
	Envelopes Envelopes
	Systems   Systems
}

// Describer derives agents' runtimes from what their accounts are.
type Describer struct {
	p Ports
}

// NewDescriber returns the describer on p.
func NewDescriber(p Ports) *Describer { return &Describer{p: p} }

// Described is an account as an invocation needs it: how a call of it
// where it is no member runs, its owner (Nobody for the organization's)
// and the host an external one's webhook sends to, and who may ask an
// external one there (empty for any other); and what the API shows of
// it: its party and the host of its webhook, whether it is askable or
// not.
type Described struct {
	Runtime Runtime
	Owner   uuid.UUID
	Host    string
	Askers  Askers
	Party   identity.Party
	Webhook string
}

// Describe derives the runtime of the agent id of kind (docs/explanation/agents.md, "The
// runtime"): an assistant is hosted; a service account is external only
// with a webhook and its owner's opt-in to this EnvelopeVersion, and
// never an integration's, a workflow's or a system account; without
// identity or integrations every service account is none.
func (d *Describer) Describe(ctx context.Context, id uuid.UUID, kind identity.Kind) (Described, error) {
	if kind != identity.KindService {
		acc := Account{Kind: kind}
		return Described{Runtime: Of(acc), Party: Party(acc)}, nil
	}
	all, err := d.describeServices(ctx, []uuid.UUID{id})
	if err != nil {
		return Described{}, err
	}
	return all[id], nil
}

// describeServices describes each service account of ids as Describe
// does, with one read each of the accounts, their webhooks, their opt-ins
// and the system accounts for all of them, so a list of users costs four
// reads, not four per agent.
func (d *Describer) describeServices(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Described, error) {
	out := make(map[uuid.UUID]Described, len(ids))
	for _, id := range ids {
		out[id] = Described{Runtime: None, Party: identity.PartyAgent}
	}
	if d.p.Agents == nil || d.p.Webhooks == nil || len(ids) == 0 {
		return out, nil
	}
	agents, err := d.p.Agents.AgentsOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read the agents: %w", err)
	}
	hooks, err := d.p.Webhooks.WebhooksOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read the agents' webhooks: %w", err)
	}
	envelopes, err := d.p.Envelopes.EnvelopesOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read the agents' opt-ins: %w", err)
	}
	var systems []uuid.UUID
	if d.p.Systems != nil {
		if systems, err = d.p.Systems.SystemAccountsAmong(ctx, ids); err != nil {
			return nil, fmt.Errorf("read the system accounts: %w", err)
		}
	}
	for _, id := range ids {
		a, found := agents[id]
		hook := hooks[id]
		acc := a.Account
		// Identity gives every service account but a workflow's keyless one.
		acc.Kind, acc.Keyless = identity.KindService, acc.Keyless || !found
		acc.Integration = acc.Integration || hook.Integration
		acc.System = slices.Contains(systems, id)
		acc.Webhook = hook.Host != ""
		i := slices.IndexFunc(envelopes, func(e Envelope) bool { return e.AgentID == id && e.Version == EnvelopeVersion })
		acc.OptedIn = i >= 0
		agent := described(acc, a.Owner, hook.Host)
		if agent.Runtime == External {
			agent.Askers = envelopes[i].For(a.Owner)
		}
		out[id] = agent
	}
	return out, nil
}

// DescribeServices implements identity.Runtimes: what each service
// account of ids is to the API, as Describe derives it: an external agent
// with whether a call reaches it where it is no member (askable), who may
// ask it there and its webhook's host, a workflow's or a system account.
func (d *Describer) DescribeServices(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Described, error) {
	all, err := d.describeServices(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]identity.Described, len(all))
	for id, described := range all {
		shown := identity.Described{Party: described.Party}
		if described.Party == identity.PartyAgent {
			shown.Runtime, shown.Askable, shown.Host = identity.RuntimeExternal, described.Runtime == External, described.Webhook
			shown.Askers = string(described.Askers)
		}
		out[id] = shown
	}
	return out, nil
}

// described is a service account acc of owner whose webhook sends to
// host: its host as a call needs it while it is external, and as the API
// shows it while it is an agent.
func described(acc Account, owner uuid.UUID, host string) Described {
	out := Described{Runtime: Of(acc), Owner: owner, Party: Party(acc)}
	if out.Runtime == External {
		out.Host = host
	}
	if out.Party == identity.PartyAgent {
		out.Webhook = host
	}
	return out
}
