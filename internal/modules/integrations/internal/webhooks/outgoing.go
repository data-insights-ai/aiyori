// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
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
	queued = false
	for _, h := range hooks {
		inserted, err := s.fire(ctx, h, channelID, messageID)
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

// fire queues the message for the outgoing webhook h when it triggers h,
// as an invocation of h's account (ADR 0040, step 3), and says whether it
// queued it. A message too deep in a chain of agents is stored skipped
// and its invocation refused, so a second event queues nothing either.
func (s *Service) fire(ctx context.Context, h integrations.Integration, channelID, messageID uuid.UUID) (bool, error) {
	m, text, skip, err := s.triggerText(ctx, h, channelID, messageID)
	if err != nil || skip || h.PausedAt != nil || !integrations.Triggers(h.TriggerWords, text) {
		return false, err
	}
	now := s.Now()
	d := integrations.Delivery{
		ID: uuid.NewV7(), IntegrationID: h.ID, ChannelID: channelID, MessageID: messageID, InvocationID: uuid.NewV7(),
		Status: egress.DeliveryPending, NextAttemptAt: &now, CreatedAt: now, UpdatedAt: now,
	}
	if invocations.TooDeep(m.AgentDepth) {
		d.Status, d.NextAttemptAt, d.Error = egress.DeliverySkipped, nil, "the chain of agents is too deep"
	}
	return s.logged(ctx, d, func(ctx context.Context) error {
		_, err := s.Invocations.Fire(ctx, invocations.Firing{
			ID: d.InvocationID, Agent: h.AccountID, Asker: m.AuthorID, Channel: channelID, Message: messageID,
			Trigger: invocations.TriggerOutgoingWebhook, Depth: m.AgentDepth,
		})
		return err
	})
}

// triggerText is the message and its text, or skip when nothing may fire:
// its author is an integration, it is gone or not readable for h's
// account, or its channel is encrypted.
func (s *Service) triggerText(ctx context.Context, h integrations.Integration, channelID, messageID uuid.UUID) (chat.MessageView, string, bool, error) {
	as := integrations.AsAccount(ctx, h.AccountID)
	m, err := s.Chat.Message(as, messageID)
	if integrations.NotFound(err) {
		return chat.MessageView{}, "", true, nil
	}
	if err != nil {
		return chat.MessageView{}, "", false, err
	}
	bot, err := s.Store.IsIntegrationAccount(ctx, m.AuthorID)
	if err != nil || bot || m.Deleted() {
		return chat.MessageView{}, "", true, err
	}
	bodies, err := s.Bodies.Bodies(as, channelID, []uuid.UUID{messageID})
	if errors.Is(err, chat.ErrEncrypted) {
		return chat.MessageView{}, "", true, nil
	}
	return m, bodies[messageID], false, err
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
