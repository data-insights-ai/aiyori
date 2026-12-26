// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks

import (
	"context"
	"encoding/json/v2"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// ADR 0040: a service account's webhook delivery is an agent's invocation.
// A member's delivery is logged as one with trigger membership; an
// external agent that is no member and that a message asked gets its
// envelope, with a read handle instead of the message.

// reachedLogged queues d for a member service account and logs it as the
// account's invocation, asked by the message's author; a workflow's step
// opened its call with the message, which d then delivers.
func (s *Service) reachedLogged(ctx context.Context, h integrations.Integration, r reached, d integrations.Delivery) (bool, error) {
	if r.asked != (uuid.UUID{}) {
		d.InvocationID = r.asked
		return s.logged(ctx, d, opened)
	}
	d.InvocationID = uuid.NewV7()
	return s.logged(ctx, d, func(ctx context.Context) error {
		return s.Invocations.Reached(ctx, d.InvocationID, h.AccountID, r.message.AuthorID, d.ChannelID, d.MessageID)
	})
}

// logged queues d and logs its invocation d.InvocationID in one
// transaction: the delivery worker never finds one without the other, and
// a job that fails between them leaves neither, so its retry does both.
// The delivery goes first: an outbox event that comes twice queues
// nothing the second time and logs nothing either. A delivery stored
// failed for a full queue closes its invocation at once.
func (s *Service) logged(ctx context.Context, d integrations.Delivery, log func(context.Context) error) (bool, error) {
	queued := false
	err := s.Store.InTx(ctx, func(ctx context.Context, tx integrations.Store) error {
		inserted, full, err := queueOn(ctx, tx, d)
		if err != nil || !inserted {
			return err
		}
		queued = true
		if err := log(ctx); err != nil || !full {
			return err
		}
		return s.Invocations.Delivered(ctx, d.InvocationID, false)
	})
	return queued && err == nil, err
}

// opened logs nothing: chat opened the invocation as the message asked.
func opened(context.Context) error { return nil }

// envelopes queues the envelope of each external agent that the message
// asked where it is no member, to its account's webhook; false when it
// queued none. An agent whose webhook is gone meanwhile is unreachable.
func (s *Service) envelopes(ctx context.Context, channelID, messageID uuid.UUID) (bool, error) {
	asked, err := s.Invocations.ExternalOf(ctx, messageID)
	if err != nil || len(asked) == 0 {
		return false, err
	}
	hooks, err := s.Store.AccountWebhooks(ctx)
	if err != nil {
		return false, err
	}
	byAccount := make(map[uuid.UUID]integrations.Integration, len(hooks))
	for _, h := range hooks {
		byAccount[h.AccountID] = h
	}
	now := s.Now()
	queued := false
	for _, inv := range asked {
		h, ok := byAccount[inv.AgentID]
		if !ok || inv.ChannelID != channelID {
			if err := s.Invocations.Delivered(ctx, inv.ID, false); err != nil {
				return queued, err
			}
			continue
		}
		inserted, err := s.logged(ctx, integrations.Delivery{
			ID: uuid.NewV7(), IntegrationID: h.ID, ChannelID: channelID, MessageID: messageID, InvocationID: inv.ID,
			Status: egress.DeliveryPending, NextAttemptAt: &now, CreatedAt: now, UpdatedAt: now,
		}, opened)
		if err != nil {
			return queued, err
		}
		queued = queued || inserted
	}
	return queued, nil
}

// envelope is what an external agent's webhook receives for a call
// where it is no member (InvocationEnvelope): ids, the grant and the
// read handle, never text.
type envelope struct {
	Type            string    `json:"type"`
	Version         int       `json:"version"`
	DeliveryID      uuid.UUID `json:"deliveryId"`
	WebhookID       uuid.UUID `json:"webhookId"`
	AccountID       uuid.UUID `json:"accountId"`
	InvocationID    uuid.UUID `json:"invocationId"`
	ChannelID       uuid.UUID `json:"channelId"`
	MessageID       uuid.UUID `json:"messageId"`
	ThreadRootID    uuid.UUID `json:"threadRootId,omitzero"`
	ReplyID         uuid.UUID `json:"replyId"`
	AskerID         uuid.UUID `json:"askerId"`
	Grant           string    `json:"grant"`
	Documents       bool      `json:"documents"`
	Hops            int       `json:"hops"`
	Handle          string    `json:"handle"`
	HandleExpiresAt time.Time `json:"handleExpiresAt"`
	CreatedAt       time.Time `json:"createdAt"`
}

// attemptEnvelope sends d's envelope when its invocation is an external
// agent's without membership, with a new token of its read handle each
// attempt; false for a member's delivery, which sends today's payload.
// An invocation that closed or whose handle ended meanwhile sends
// nothing.
func (s *Service) attemptEnvelope(ctx context.Context, h integrations.Integration, d integrations.Delivery) (integrations.Delivery, bool) {
	handed, ok, err := s.Invocations.Hand(ctx, d.InvocationID)
	switch {
	case errors.Is(err, invocations.ErrNotExternal), errors.Is(err, invocations.ErrHandleEnded), errors.Is(err, invocations.ErrNotFound):
		d.Status, d.NextAttemptAt, d.Error = egress.DeliverySkipped, nil, "the call ended before its envelope was sent"
		return d, true
	case err != nil:
		return s.outcome(d, 0, err), true
	case !ok:
		return d, false
	}
	// The token just minted never leaves when the call may no longer
	// reach the agent: the skip closes the call and ends its handle.
	live, err := s.stillAsked(ctx, h, handed.Invocation)
	if err != nil {
		return s.outcome(d, 0, err), true
	}
	if !live {
		return skipped(d), true
	}
	body, err := json.Marshal(envelope{
		Type: "invocation", Version: invocations.EnvelopeVersion, DeliveryID: d.ID, WebhookID: h.ID, AccountID: h.AccountID,
		InvocationID: handed.ID, ChannelID: handed.ChannelID, MessageID: handed.MessageID, ThreadRootID: handed.ThreadRootID,
		ReplyID: handed.ReplyID, AskerID: handed.AskerID, Grant: string(handed.Grant.Reach), Documents: handed.Grant.Documents,
		Hops: handed.Hops, Handle: handed.Token, HandleExpiresAt: handed.ExpiresAt, CreatedAt: handed.CreatedAt,
	})
	if err != nil {
		return s.outcome(d, 0, err), true
	}
	resp, err := s.Send(ctx, h, body, d.ID)
	return s.outcome(d, resp.Status, err), true
}

// invocationEnded closes d's invocation once d ended for good.
func (s *Service) invocationEnded(ctx context.Context, d integrations.Delivery) error {
	if d.InvocationID == (uuid.UUID{}) || d.Status == egress.DeliveryPending {
		return nil
	}
	return s.Invocations.Delivered(ctx, d.InvocationID, d.Status == egress.DeliveryDelivered)
}

// stillAsked reports whether inv may still reach h's account, checked
// again at each attempt as a member's delivery is (readable): the account
// is there and enabled, and the message that asked is not deleted and
// still in its conversation for the asker. A call that may not is skipped
// and so closes with its handle (invocationEnded).
func (s *Service) stillAsked(ctx context.Context, h integrations.Integration, inv invocations.Invocation) (bool, error) {
	account, err := s.Accounts.ServiceAccount(ctx, h.AccountID)
	if errors.Is(err, identity.ErrNotFound) {
		return false, nil
	}
	if err != nil || account.Disabled {
		return false, err
	}
	m, err := s.Chat.Message(integrations.AsAccount(ctx, inv.AskerID), inv.MessageID)
	if integrations.NotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return !m.Deleted() && m.ChannelID == inv.ChannelID, nil
}
