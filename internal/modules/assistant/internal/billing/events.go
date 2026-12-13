// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// Admins lists the enabled admins; identity.Service answers it.
type Admins interface {
	AdminIDs(ctx context.Context) ([]uuid.UUID, error)
}

// changed is billing.changed for the admins, who manage the policy, the
// people's limits and the search model.
func (s *Service) changed(ctx context.Context) (assistant.Event, error) {
	ev := assistant.Event{Type: assistant.BillingChanged}
	if s.admins == nil {
		return ev, nil
	}
	admins, err := s.admins.AdminIDs(ctx)
	if err != nil {
		return ev, fmt.Errorf("list the admins: %w", err)
	}
	for _, id := range admins {
		ev.Topics = append(ev.Topics, chat.UserTopic(id))
	}
	return ev, nil
}

// event is ai_key.updated for whoever manages the key: the admins for
// the organization's, the admins and the channel's members (its owners
// among them, who refetch; the others are refused) for a channel's, and
// only its person for a person's, which no admin manages.
func (s *Service) event(ctx context.Context, k Key) (assistant.Event, error) {
	ev := assistant.Event{Type: assistant.AIKeyUpdated, ID: k.ID, Scope: string(k.Scope), OwnerID: k.OwnerID}
	if k.Scope == runs.ScopePerson {
		ev.Topics = []string{chat.UserTopic(k.OwnerID)}
		return ev, nil
	}
	if k.Scope == runs.ScopeChannel {
		ev.Topics = []string{chat.ChannelTopic(k.OwnerID)}
	}
	if s.admins == nil {
		return ev, nil
	}
	admins, err := s.admins.AdminIDs(ctx)
	if err != nil {
		return ev, fmt.Errorf("list the admins: %w", err)
	}
	for _, id := range admins {
		ev.Topics = append(ev.Topics, chat.UserTopic(id))
	}
	return ev, nil
}
