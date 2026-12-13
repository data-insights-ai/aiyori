// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Hears are the core events integrations act on, each a durable job
// (module.Provides.Hears): a new message for the outgoing webhooks, an
// answer to a form for the incoming webhook that posted it, both queued at
// most once per webhook and message (InsertDelivery), so a job that runs
// again queues nothing more; and an account disabled or a member removed
// from a channel, which pause the webhooks that person created there.
func (s *Service) Hears() map[module.CoreEvent]module.Hear {
	return map[module.CoreEvent]module.Hear{
		module.CoreEvent(chat.MessagePosted): func(ctx context.Context, payload []byte) error {
			ids, err := idsOf(payload, chat.MessagePosted, false)
			if err != nil {
				return err
			}
			return s.MessagePosted(ctx, ids.ChannelID, ids.MessageID)
		},
		module.CoreEvent(chat.InteractionAnswered): func(ctx context.Context, payload []byte) error {
			ids, err := idsOf(payload, chat.InteractionAnswered, true)
			if err != nil {
				return err
			}
			return s.InteractionAnswered(ctx, ids.ChannelID, ids.MessageID, ids.UserID)
		},
		module.CoreEvent(identity.AccountDisabled): func(ctx context.Context, payload []byte) error {
			ids, err := userOf(payload, string(identity.AccountDisabled))
			if err != nil {
				return err
			}
			return s.CreatorDisabled(ctx, ids.UserID)
		},
		module.CoreEvent(chat.MemberRemoved): func(ctx context.Context, payload []byte) error {
			ids, err := userOf(payload, string(chat.MemberRemoved))
			if err == nil && ids.ChannelID == (uuid.UUID{}) {
				err = fmt.Errorf("integrations: %s without its channel", chat.MemberRemoved)
			}
			if err != nil {
				return err
			}
			return s.CreatorLeft(ctx, ids.ChannelID, ids.UserID)
		},
	}
}

// idsOf reads an event's ids; one without its message, or without who
// answered when byUser, is an error the job retries and then discards.
func idsOf(payload []byte, event chat.EventType, byUser bool) (module.EventIDs, error) {
	ids, err := module.ParseEventIDs(payload)
	if err == nil && (ids.MessageID == (uuid.UUID{}) || byUser && ids.UserID == (uuid.UUID{})) {
		err = fmt.Errorf("integrations: %s without its ids", event)
	}
	return ids, err
}

// userOf reads the ids of an event about a person; one without the person
// is an error the job retries and then discards.
func userOf(payload []byte, event string) (module.EventIDs, error) {
	ids, err := module.ParseEventIDs(payload)
	if err == nil && ids.UserID == (uuid.UUID{}) {
		err = fmt.Errorf("integrations: %s without its person", event)
	}
	return ids, err
}
