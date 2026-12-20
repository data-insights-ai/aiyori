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

// Ports are what describing an agent reads: identity's service accounts,
// integrations' webhooks and the owners' opt-ins. Without Agents or
// Webhooks every service account is none.
type Ports struct {
	Agents    Agents
	Webhooks  module.Webhooks
	Envelopes Envelopes
}

// Describer derives agents' runtimes from what their accounts are.
type Describer struct {
	p Ports
}

// NewDescriber returns the describer on p.
func NewDescriber(p Ports) *Describer { return &Describer{p: p} }

// Described is an agent as an invocation needs it: its runtime, its
// owner (Nobody for the organization's) and the host an external one's
// webhook sends to.
type Described struct {
	Runtime Runtime
	Owner   uuid.UUID
	Host    string
}

// Describe derives the runtime of the agent id of kind (docs/explanation/agents.md, "The
// runtime"): an assistant is hosted; a service account is external only
// with a webhook and its owner's opt-in to this EnvelopeVersion, and
// never an integration's or a workflow's; without identity or
// integrations every service account is none.
func (d *Describer) Describe(ctx context.Context, id uuid.UUID, kind identity.Kind) (Described, error) {
	if kind != identity.KindService {
		return Described{Runtime: Of(Account{Kind: kind})}, nil
	}
	all, err := d.describeServices(ctx, []uuid.UUID{id})
	if err != nil {
		return Described{}, err
	}
	return all[id], nil
}

// describeServices describes each service account of ids as Describe
// does, with one read of the accounts, their webhooks and their opt-ins
// for all of them, so a list of users costs three reads, not three per
// agent.
func (d *Describer) describeServices(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Described, error) {
	out := make(map[uuid.UUID]Described, len(ids))
	for _, id := range ids {
		out[id] = Described{Runtime: None}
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
	for _, id := range ids {
		a, hook := agents[id], hooks[id]
		acc := a.Account
		acc.Integration = acc.Integration || hook.Integration
		acc.Webhook = hook.Host != ""
		acc.OptedIn = slices.ContainsFunc(envelopes, func(e Envelope) bool { return e.AgentID == id && e.Version == EnvelopeVersion })
		described := Described{Runtime: Of(acc), Owner: a.Owner}
		if described.Runtime == External {
			described.Host = hook.Host
		}
		out[id] = described
	}
	return out, nil
}

// ServiceRuntimes implements identity.Runtimes: the runtime of each
// service account of ids, as Describe derives it, for identity to show.
func (d *Describer) ServiceRuntimes(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Runtime, error) {
	all, err := d.describeServices(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]identity.Runtime, len(all))
	for id, described := range all {
		out[id] = identity.Runtime(described.Runtime)
	}
	return out, nil
}
