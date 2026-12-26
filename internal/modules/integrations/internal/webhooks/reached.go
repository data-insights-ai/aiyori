// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
	"github.com/data-insights-ai/aiyori/internal/chat/stepask"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// Reason is how a message reaches a service account: the first that
// applies of a direct message, a mention, a reply in a thread it follows.
type Reason string

// The reasons, as the payload's type names them.
const (
	ReasonDirect  Reason = "direct_message"
	ReasonMention Reason = "mention"
	ReasonThread  Reason = "thread_reply"
)

// accountsReached queues a new message for the webhook of each service
// account it reaches, among the conversation's members; false when it
// queued none. Only members count: a thread's followers are members, and
// a mention of an account outside the conversation would send what the
// account may not read.
func (s *Service) accountsReached(ctx context.Context, channelID, messageID uuid.UUID) (bool, error) {
	hooks, err := s.Store.AccountWebhooks(ctx)
	if err != nil || len(hooks) == 0 {
		return false, err
	}
	members, err := s.members.Members(ctx, channelID)
	if err != nil {
		return false, err
	}
	byAccount := make(map[uuid.UUID]integrations.Integration, len(hooks))
	for _, h := range hooks {
		byAccount[h.AccountID] = h
	}
	now := s.Now()
	queued := false
	for _, id := range members {
		h, ok := byAccount[id]
		if !ok {
			continue
		}
		r, err := s.reach(ctx, h, channelID, messageID)
		if err != nil {
			return queued, err
		}
		if r.reason == "" {
			continue
		}
		inserted, err := s.reachedLogged(ctx, h, r, integrations.Delivery{
			ID: uuid.NewV7(), IntegrationID: h.ID, ChannelID: channelID, MessageID: messageID,
			Status: egress.DeliveryPending, NextAttemptAt: &now, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return queued, err
		}
		queued = queued || inserted
	}
	return queued, nil
}

// reached is how a message reaches an account, read as the account.
type reached struct {
	reason  Reason
	message chat.MessageView
	// text is the message's text; empty in an end-to-end encrypted
	// conversation, which the server cannot read.
	text string
	// asked is the call of a workflow's step the message asked the account
	// with, reply the id that answers it; zero for any other message.
	asked, reply uuid.UUID
}

// reach reads the message as h's account and says how it reaches it; no
// reason when it does not, or no longer does (readable). A service account's
// or an assistant's message reaches none, so two tools cannot answer each
// other forever and an answer that streams sends nothing, but one with
// which a workflow's step asks the account does: its call was admitted at
// its depth, and ends with the step.
func (s *Service) reach(ctx context.Context, h integrations.Integration, channelID, messageID uuid.UUID) (reached, error) {
	m, ok, err := s.readable(ctx, h, channelID, messageID)
	if err != nil || !ok {
		return reached{}, err
	}
	call, asked, err := s.Invocations.StepAsked(ctx, h.AccountID, messageID)
	if err != nil || !asked && m.AuthorKind != identity.KindPerson {
		return reached{}, err
	}
	as := integrations.AsAccount(ctx, h.AccountID)
	c, err := s.Chat.Channel(as, channelID)
	if integrations.NotFound(err) {
		return reached{}, nil
	}
	if err != nil {
		return reached{}, err
	}
	bodies, err := s.Bodies.Bodies(as, channelID, []uuid.UUID{messageID})
	if err != nil && !errors.Is(err, chat.ErrEncrypted) {
		return reached{}, err
	}
	r := reached{message: m, text: bodies[messageID], asked: call.ID, reply: call.ReplyID}
	switch {
	case c.Kind == chat.KindDirect:
		r.reason = ReasonDirect
	case slices.Contains(mentions.Parse(r.text).People, h.AccountID):
		r.reason = ReasonMention
	case m.Reply():
		following, err := s.follows(as, m.ThreadRootID)
		if err != nil || !following {
			return reached{}, err
		}
		r.reason = ReasonThread
	}
	return r, nil
}

// readable is the message as h's account reads it; false when nothing
// may reach the account: it is disabled or gone, may not read the
// message, or wrote it itself.
func (s *Service) readable(ctx context.Context, h integrations.Integration, channelID, messageID uuid.UUID) (chat.MessageView, bool, error) {
	account, err := s.Accounts.ServiceAccount(ctx, h.AccountID)
	if errors.Is(err, identity.ErrNotFound) {
		return chat.MessageView{}, false, nil
	}
	if err != nil || account.Disabled {
		return chat.MessageView{}, false, err
	}
	m, err := s.Chat.Message(integrations.AsAccount(ctx, h.AccountID), messageID)
	if integrations.NotFound(err) {
		return chat.MessageView{}, false, nil
	}
	if err != nil {
		return chat.MessageView{}, false, err
	}
	ok := !m.Deleted() && m.ChannelID == channelID && m.AuthorID != h.AccountID
	return m, ok, nil
}

// follows reports whether the account in ctx follows the thread of root.
func (s *Service) follows(ctx context.Context, rootID uuid.UUID) (bool, error) {
	root, err := s.Chat.Message(ctx, rootID)
	if integrations.NotFound(err) {
		return false, nil
	}
	return root.Following, err
}

// accountPayload is what a service account's webhook receives: ids, and
// the text only while one of the account's keys may read it.
type accountPayload struct {
	Type         Reason    `json:"type"`
	DeliveryID   uuid.UUID `json:"deliveryId"`
	WebhookID    uuid.UUID `json:"webhookId"`
	AccountID    uuid.UUID `json:"accountId"`
	ChannelID    uuid.UUID `json:"channelId"`
	MessageID    uuid.UUID `json:"messageId"`
	AuthorID     uuid.UUID `json:"authorId"`
	ThreadRootID uuid.UUID `json:"threadRootId,omitzero"`
	// ReplyID names the call of a workflow's step to the answer.
	ReplyID  uuid.UUID `json:"replyId,omitzero"`
	Markdown string    `json:"markdown,omitzero"`
	// Ask is the text of a workflow's step read apart, sent with it.
	Ask       *stepask.Ask `json:"ask,omitzero"`
	CreatedAt time.Time    `json:"createdAt"`
}

// ask is the text read apart when a workflow's step asks the account with
// it; nil for any other message.
func (r reached) ask(account uuid.UUID) *stepask.Ask {
	if r.asked == (uuid.UUID{}) {
		return nil
	}
	return new(stepask.Read(account, r.text))
}

// attemptAccount sends a delivery of a service account's webhook once,
// deciding again how the message reaches the account and what of it the
// account's keys may read: an edit, a left conversation or a revoked key
// counts from the moment it happened. The answer's body is not read; the
// tool posts through the API with the account's key.
func (s *Service) attemptAccount(ctx context.Context, h integrations.Integration, d integrations.Delivery) integrations.Delivery {
	if d.InvocationID != (uuid.UUID{}) {
		if sent, ok := s.attemptEnvelope(ctx, h, d); ok {
			return sent
		}
	}
	r, err := s.reach(ctx, h, d.ChannelID, d.MessageID)
	if err != nil {
		return s.outcome(d, 0, err)
	}
	if r.reason == "" {
		return skipped(d)
	}
	p := accountPayload{
		Type: r.reason, DeliveryID: d.ID, WebhookID: h.ID, AccountID: h.AccountID, ChannelID: d.ChannelID,
		MessageID: d.MessageID, AuthorID: r.message.AuthorID, ThreadRootID: r.message.ThreadRootID, ReplyID: r.reply, CreatedAt: r.message.CreatedAt,
	}
	if r.text != "" {
		reads, err := s.Accounts.KeyReads(ctx, h.AccountID, d.ChannelID)
		if err != nil {
			return s.outcome(d, 0, err)
		}
		if reads {
			p.Markdown, p.Ask = r.text, r.ask(h.AccountID)
		}
	}
	body, err := json.Marshal(p)
	if err != nil {
		return s.outcome(d, 0, err)
	}
	resp, err := s.Send(ctx, h, body, d.ID)
	return s.outcome(d, resp.Status, err)
}
