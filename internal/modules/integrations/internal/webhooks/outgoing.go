// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// MessagePosted queues the message for the webhook of each service
// account it reaches (accountsReached) and for each outgoing webhook of
// its channel that it triggers. The outbox relay calls it for every
// message.posted event, at least once; a message is queued once per
// webhook. Messages of integration accounts trigger nothing, so two
// webhooks cannot answer each other forever, and neither do messages of
// end-to-end encrypted channels; a paused webhook queues nothing. Each
// webhook reads the message as its own account: one that left a private
// channel learns nothing of it.
func (s *Service) MessagePosted(ctx context.Context, channelID, messageID uuid.UUID) error {
	queued, err := s.accountsReached(ctx, channelID, messageID)
	if err == nil {
		var asked bool
		asked, err = s.envelopes(ctx, channelID, messageID)
		queued = queued || asked
	}
	if queued {
		s.Wake()
	}
	if err != nil {
		return err
	}
	hooks, err := s.Store.OutgoingOfChannel(ctx, channelID)
	if err != nil || len(hooks) == 0 {
		return err
	}
	now := s.Now()
	queued = false
	for _, h := range hooks {
		text, skip, err := s.triggerText(ctx, h, channelID, messageID)
		if err != nil {
			return err
		}
		if skip || h.PausedAt != nil || !integrations.Triggers(h.TriggerWords, text) {
			continue
		}
		d := integrations.Delivery{
			ID: uuid.NewV7(), IntegrationID: h.ID, ChannelID: channelID, MessageID: messageID,
			Status: egress.DeliveryPending, NextAttemptAt: &now, CreatedAt: now, UpdatedAt: now,
		}
		inserted, err := s.queue(ctx, d)
		if err != nil {
			return err
		}
		queued = queued || inserted
	}
	if queued {
		s.Wake()
	}
	return nil
}

// triggerText is the message's text, or skip when nothing may fire: its
// author is an integration, it is gone or not readable for h's account,
// or its channel is encrypted.
func (s *Service) triggerText(ctx context.Context, h integrations.Integration, channelID, messageID uuid.UUID) (string, bool, error) {
	as := integrations.AsAccount(ctx, h.AccountID)
	m, err := s.Chat.Message(as, messageID)
	if integrations.NotFound(err) {
		return "", true, nil
	}
	if err != nil {
		return "", false, err
	}
	bot, err := s.Store.IsIntegrationAccount(ctx, m.AuthorID)
	if err != nil || bot || m.Deleted() {
		return "", true, err
	}
	bodies, err := s.Bodies.Bodies(as, channelID, []uuid.UUID{messageID})
	if errors.Is(err, chat.ErrEncrypted) {
		return "", true, nil
	}
	return bodies[messageID], false, err
}

// Wake makes the delivery worker look for due deliveries now.
func (s *Service) Wake() { s.Waker() }

// maxPending is how many deliveries an integration keeps waiting; one
// queued beyond fails at once, so a receiver that falls behind (or a
// flood of messages) fills no queue without end. The count and the insert
// are not one statement, so deliveries queued at the same moment may
// pass it by a few; the cap bounds the queue, it is no quota.
const maxPending = 500

// queue stores d; when its integration has maxPending waiting, a message's
// delivery is stored failed, so the log shows it, and an answer's is
// dropped. False when nothing was queued.
func (s *Service) queue(ctx context.Context, d integrations.Delivery) (bool, error) {
	inserted, _, err := queueOn(ctx, s.Store, d)
	return inserted, err
}

// queueOn is queue on store, which also says whether the delivery was
// stored failed for its full queue.
func queueOn(ctx context.Context, store integrations.Store, d integrations.Delivery) (bool, bool, error) {
	n, err := store.PendingDeliveries(ctx, d.IntegrationID)
	if err != nil {
		return false, false, err
	}
	if n >= maxPending && d.AnsweredBy != (uuid.UUID{}) {
		return false, false, nil
	}
	full := n >= maxPending
	if full {
		d.Status, d.NextAttemptAt, d.Error = egress.DeliveryFailed, nil, "too many deliveries wait for the receiver"
	}
	inserted, err := store.InsertDelivery(ctx, d)
	return inserted, full, err
}
