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
	if s.p.Agents == nil || s.p.Webhooks == nil {
		return Described{Runtime: RuntimeNone}, nil
	}
	a, err := s.p.Agents.Agent(ctx, id)
	if err != nil {
		return Described{}, fmt.Errorf("read the agent: %w", err)
	}
	host, integration, err := s.p.Webhooks.WebhookOf(ctx, id)
	if err != nil {
		return Described{}, fmt.Errorf("read the agent's webhook: %w", err)
	}
	e, opted, err := s.p.Store.EnvelopeOf(ctx, id)
	if err != nil {
		return Described{}, fmt.Errorf("read the agent's opt-in: %w", err)
	}
	acc := a.Account
	acc.Integration = acc.Integration || integration
	acc.Webhook, acc.OptedIn = host != "", opted && e.Version == EnvelopeVersion
	d := Described{Runtime: RuntimeOf(acc), Owner: a.Owner}
	if d.Runtime == RuntimeExternal {
		d.Host = host
	}
	return d, nil
}

// ServiceRuntimes implements identity.Runtimes: the runtime of each
// service account of ids, as Describe derives it, for identity to show.
func (s *Service) ServiceRuntimes(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Runtime, error) {
	out := make(map[uuid.UUID]identity.Runtime, len(ids))
	for _, id := range ids {
		d, err := s.Describe(ctx, id, identity.KindService)
		if err != nil {
			return nil, err
		}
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
