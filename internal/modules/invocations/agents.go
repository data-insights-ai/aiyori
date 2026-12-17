// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// EnvelopeVersion is the version of the invocation envelope Aiyori sends
// (InvocationEnvelope): an owner opts in to it, and an older opt-in sends
// none, so a receiver never gets a version it did not agree to.
const EnvelopeVersion = 1

// UseWebhooks lets the service see agents' webhooks. Integrations calls
// it once it is built, before either serves: it needs this module, so it
// cannot be handed over the other way round.
func (s *Service) UseWebhooks(w Webhooks) { s.p.Webhooks = w }

// UseAssistants lets the list of every agent show the assistants. The
// assistant module calls it once it is built, before either serves, as
// integrations calls UseWebhooks.
func (s *Service) UseAssistants(a Assistants) { s.p.Assistants = a }

// VisibleAssistants are the assistants the caller sees (Assistants);
// false when the assistant module handed none over.
func (s *Service) VisibleAssistants(ctx context.Context) ([]Hosted, bool, error) {
	if s.p.Assistants == nil {
		return nil, false, nil
	}
	out, err := s.p.Assistants.Visible(ctx)
	return out, true, err
}

// VisibleAssistant is one of them by id; ErrNotFound for any other.
func (s *Service) VisibleAssistant(ctx context.Context, id uuid.UUID) (Hosted, bool, error) {
	if s.p.Assistants == nil {
		return Hosted{}, false, nil
	}
	h, err := s.p.Assistants.VisibleOne(ctx, id)
	return h, true, err
}

// Described is an agent as an invocation needs it: its runtime, its
// owner (Nobody for the organization's) and the host an external one's
// webhook sends to.
type Described struct {
	Runtime Runtime
	Owner   uuid.UUID
	Host    string
}

// Describe derives the runtime of the agent id of kind (ADR 0040, "The
// runtime"): an assistant is hosted; a service account is external only
// with a webhook and its owner's opt-in to this EnvelopeVersion, and
// never an integration's or a workflow's; without identity or
// integrations every service account is none.
func (s *Service) Describe(ctx context.Context, id uuid.UUID, kind identity.Kind) (Described, error) {
	if kind != identity.KindService {
		return Described{Runtime: RuntimeOf(Account{Kind: kind})}, nil
	}
	all, err := s.describeServices(ctx, []uuid.UUID{id})
	if err != nil {
		return Described{}, err
	}
	return all[id], nil
}

// describeServices describes each service account of ids as Describe
// does, with one read of the accounts, their webhooks and their opt-ins
// for all of them, so a list of users costs three reads, not three per
// agent.
func (s *Service) describeServices(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Described, error) {
	out := make(map[uuid.UUID]Described, len(ids))
	for _, id := range ids {
		out[id] = Described{Runtime: RuntimeNone}
	}
	if s.p.Agents == nil || s.p.Webhooks == nil || len(ids) == 0 {
		return out, nil
	}
	agents, err := s.p.Agents.AgentsOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read the agents: %w", err)
	}
	hooks, err := s.p.Webhooks.WebhooksOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read the agents' webhooks: %w", err)
	}
	envelopes, err := s.p.Store.EnvelopesOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read the agents' opt-ins: %w", err)
	}
	for _, id := range ids {
		a, hook := agents[id], hooks[id]
		acc := a.Account
		acc.Integration = acc.Integration || hook.Integration
		acc.Webhook = hook.Host != ""
		acc.OptedIn = slices.ContainsFunc(envelopes, func(e Envelope) bool { return e.AgentID == id && e.Version == EnvelopeVersion })
		d := Described{Runtime: RuntimeOf(acc), Owner: a.Owner}
		if d.Runtime == RuntimeExternal {
			d.Host = hook.Host
		}
		out[id] = d
	}
	return out, nil
}

// ServiceRuntimes implements identity.Runtimes: the runtime of each
// service account of ids, as Describe derives it, for identity to show.
func (s *Service) ServiceRuntimes(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Runtime, error) {
	all, err := s.describeServices(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]identity.Runtime, len(all))
	for id, d := range all {
		out[id] = identity.Runtime(d.Runtime)
	}
	return out, nil
}

// conversation fills in what ask needs of the conversation channel for an
// agent described by d that is no member there: the switches, the
// channel's policy and the yeses to it; the people in it, whether a
// guest is among them, who reads no more than the conversation, and
// whether the owner of a person's external agent is, who then reads it
// as a member. members are what chat read in the message's transaction
// (chat.Invoke.Members). Without identity's people it fails, so no grant
// is decided without them.
func (s *Service) conversation(ctx context.Context, channel, agent uuid.UUID, members []uuid.UUID, d Described, ask *Ask) error {
	if s.p.People == nil {
		return errors.New("invocations: built without identity's people")
	}
	rules, err := s.p.Store.Rules(ctx, channel, agent)
	if err != nil {
		return fmt.Errorf("read the conversation's rules: %w", err)
	}
	ask.Workspace, ask.SwitchedOff, ask.Policy, ask.Yeses = rules.Workspace, rules.SwitchedOff, rules.Policy, rules.Yeses
	if ask.Members, err = s.p.People.PeopleOf(ctx, members); err != nil {
		return fmt.Errorf("read the conversation's people: %w", err)
	}
	guests, err := s.p.People.Guests(ctx, members)
	if err != nil {
		return fmt.Errorf("read the conversation's guests: %w", err)
	}
	// A member reads the whole conversation and its documents: what the
	// owner as a member caps a grant at. A guest reads the conversation
	// of its channel, but no documents: no operation that reads them is
	// open to a guest (ADR 0019).
	member := Grant{Reach: ReachConversation, Documents: true}
	ask.GuestMember, ask.GuestReads = len(guests) > 0, Grant{Reach: ReachConversation}
	ask.PersonsAgent = d.Owner != Nobody
	if ask.PersonsAgent && slices.Contains(members, d.Owner) {
		ask.OwnerMember, ask.OwnerReads = true, member
	}
	return nil
}
