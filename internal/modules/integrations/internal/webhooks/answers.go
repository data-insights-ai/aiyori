// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// Answers to the buttons and forms of an incoming webhook's messages go to
// its action URL, signed and queued like an outgoing webhook's messages.

// InteractionAnswered queues an answer to a message with buttons or a form
// for the incoming webhook that posted it, when that webhook has an action
// URL and is not paused. The outbox relay calls it for every
// interaction.answered event, at least once; an answer is queued once.
// Each webhook reads the message as its own account, so only the one that
// posted it sends anything.
func (s *Service) InteractionAnswered(ctx context.Context, channelID, messageID, userID uuid.UUID) error {
	hooks, err := s.Store.IntegrationsOfChannel(ctx, channelID)
	if err != nil {
		return err
	}
	now := s.Now()
	for _, h := range hooks {
		if h.Kind != integrations.KindIncoming || h.URL == "" || h.PausedAt != nil {
			continue
		}
		m, err := s.Chat.Message(integrations.AsAccount(ctx, h.AccountID), messageID)
		if integrations.NotFound(err) || err == nil && m.AuthorID != h.AccountID {
			continue
		}
		if err != nil {
			return err
		}
		// A message its workflow posted after the copy is the workflow's,
		// whose own post step sends its answers (ADR 0037); those from
		// before still go from here.
		if h.CopiedAt != nil && !m.CreatedAt.Before(*h.CopiedAt) {
			return nil
		}
		inserted, err := s.queue(ctx, integrations.Delivery{
			ID: uuid.NewV7(), IntegrationID: h.ID, ChannelID: channelID, MessageID: messageID, AnsweredBy: userID,
			Status: egress.DeliveryPending, NextAttemptAt: &now, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		if inserted {
			s.Wake()
		}
		return nil // a message has one author
	}
	return nil
}

// answerReply is what an action URL may answer: text to post in the
// message's thread, a new UI for the message, or closing it.
type answerReply struct {
	Reply
	UI     jsontext.Value `json:"ui"`
	Closed bool           `json:"closed"`
}

// answerBody builds the body for an answer's delivery, reading the answer
// as the webhook's account when it is sent: an answer erased meanwhile, or
// a message deleted, sends nothing.
func (s *Service) answerBody(ctx context.Context, h integrations.Integration, d integrations.Delivery) ([]byte, chat.MessageView, error) {
	m, err := s.Chat.Message(ctx, d.MessageID)
	if err != nil {
		return nil, chat.MessageView{}, err
	}
	a, err := s.Chat.InteractionAnswerOf(ctx, d.MessageID, d.AnsweredBy)
	if err != nil {
		return nil, chat.MessageView{}, err
	}
	body, err := json.Marshal(integrations.AnswerPayload{
		Type: "interaction.answered", DeliveryID: d.ID, WebhookID: h.ID, ChannelID: h.ChannelID, MessageID: m.ID,
		ThreadRootID: m.ThreadRootID,
		Answer:       integrations.DeliveredAnswer{UserID: a.UserID, Action: a.Action, Values: integrations.ValuesOf(a.Values), AnsweredAt: a.AnsweredAt},
	})
	return body, m, err
}

// applyAnswerReply does what the action URL answered, as the webhook's
// account: it posts text in the message's thread and changes or closes
// the message. An empty or unreadable answer does nothing; a UI outside
// the catalog is refused like one posted.
func (s *Service) applyAnswerReply(ctx context.Context, h integrations.Integration, m chat.MessageView, body []byte) error {
	var r answerReply
	if len(body) == 0 || json.Unmarshal(body, &r) != nil {
		return nil
	}
	var errs []error
	if r.Body() != "" {
		root := m.ThreadRootID
		if root == (uuid.UUID{}) {
			root = m.ID
		}
		_, err := s.Post(ctx, h, h.ChannelID, chat.NewMessage{Markdown: r.Body(), ThreadRootID: root})
		errs = append(errs, err)
	}
	change := chat.InteractionChange{Close: r.Closed}
	if len(r.UI) > 0 {
		ui, err := rich.ParseUI(r.UI)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		change.UI = &ui
	}
	if change.UI != nil || change.Close {
		_, err := s.Chat.UpdateInteraction(integrations.AsAccount(ctx, h.AccountID), m.ID, change)
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// attemptAnswer sends an answer's delivery once, like attempt.
func (s *Service) attemptAnswer(ctx context.Context, h integrations.Integration, d integrations.Delivery) integrations.Delivery {
	body, m, err := s.answerBody(ctx, h, d)
	if integrations.NotFound(err) {
		return skipped(d)
	}
	if err != nil {
		return s.outcome(d, 0, err)
	}
	resp, err := s.Send(ctx, h, body, d.ID)
	if err != nil {
		return s.outcome(d, resp.Status, err)
	}
	d = s.outcome(d, resp.Status, nil)
	if err := s.applyAnswerReply(ctx, h, m, resp.Body); err != nil {
		d.Error = "the reply was not applied"
	}
	return d
}

// skipped is d with nothing left to send: its message or answer is gone,
// or the webhook's account may no longer read it.
func skipped(d integrations.Delivery) integrations.Delivery {
	d.Status, d.NextAttemptAt, d.Error = egress.DeliverySkipped, nil, "the message is gone or no longer readable"
	return d
}
