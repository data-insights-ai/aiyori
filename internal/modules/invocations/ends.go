// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"errors"
	"fmt"
	"uuid"
)

// What happens elsewhere in Aiyori and ends read handles (docs/explanation/agents.md, "The
// read handle"): the module hears identity's and chat's events and ends
// the handles each scopes, closing their calls (End). Each may run twice;
// a handle ends once.

// AccountDisabled ends, for an account disabled or erased (identity's
// account.disabled), the handles of the calls it asked, of its own calls
// as an agent, and of the agents it owns: identity disables them with
// it or hands an assistant to the organization, so their owner changes.
func (s *Service) AccountDisabled(ctx context.Context, account uuid.UUID) error {
	owned, err := s.owned(ctx, account)
	if err != nil {
		return err
	}
	events := []HandleEvent{{Reason: EndAskerDisabled, Asker: account}, {Reason: EndAgentDisabled, Agent: account}}
	for _, agent := range owned {
		events = append(events, HandleEvent{Reason: EndOwnerChanged, Agent: agent})
	}
	return s.endAll(ctx, events)
}

// MemberLeft ends, for a person who left the conversation or was removed
// (chat's member.removed), the handles of the calls they asked there and
// those of their own agents there: a person's external agent reads only
// where its owner is a member.
func (s *Service) MemberLeft(ctx context.Context, channel, person uuid.UUID) error {
	owned, err := s.owned(ctx, person)
	if err != nil {
		return err
	}
	events := []HandleEvent{{Reason: EndAskerLeft, Asker: person, Channel: channel}}
	for _, agent := range owned {
		events = append(events, HandleEvent{Reason: EndOwnerLeft, Agent: agent, Channel: channel})
	}
	return s.endAll(ctx, events)
}

// MessageChanged ends the handles of the calls a message asked once it is
// edited or deleted (chat's message.edited and message.deleted): the
// mention that asked may be gone.
func (s *Service) MessageChanged(ctx context.Context, message uuid.UUID, deleted bool) error {
	reason := EndMentionEdited
	if deleted {
		reason = EndMentionDeleted
	}
	_, err := s.End(ctx, HandleEvent{Reason: reason, Message: message})
	return err
}

// KeysChanged ends the handles of an agent one of whose keys or grants
// was issued or revoked (identity's api_keys.changed). The event does not
// say which, so an issued key ends them too: a call whose credential may
// have gone stops rather than reads on.
func (s *Service) KeysChanged(ctx context.Context, account uuid.UUID) error {
	_, err := s.End(ctx, HandleEvent{Reason: EndAccessRevoked, Agent: account})
	return err
}

// endAll ends the handles of each event.
func (s *Service) endAll(ctx context.Context, events []HandleEvent) error {
	for _, e := range events {
		if _, err := s.End(ctx, e); err != nil {
			return fmt.Errorf("end handles (%s): %w", e.Reason, err)
		}
	}
	return nil
}

// owned are the agents person owns; without identity's owners it fails,
// so no owner's event passes unheard.
func (s *Service) owned(ctx context.Context, person uuid.UUID) ([]uuid.UUID, error) {
	if s.p.Owners == nil {
		return nil, errors.New("invocations: built without identity's owners of agents")
	}
	return s.p.Owners.AgentsOwnedBy(ctx, person)
}
