// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// The payloads outgoing webhooks and slash commands send (ADR 0033: a
// public format), which a workflow's call sends as the trigger's event
// too: for a workflow, webhookId is its endpoint's id.

// MessagePostedPayload is what an outgoing webhook receives.
type MessagePostedPayload struct {
	Type         string    `json:"type"`
	DeliveryID   uuid.UUID `json:"deliveryId"`
	WebhookID    uuid.UUID `json:"webhookId"`
	ChannelID    uuid.UUID `json:"channelId"`
	ChannelName  string    `json:"channelName"`
	MessageID    uuid.UUID `json:"messageId"`
	AuthorID     uuid.UUID `json:"authorId"`
	ThreadRootID uuid.UUID `json:"threadRootId,omitzero"`
	Markdown     string    `json:"markdown"`
	CreatedAt    time.Time `json:"createdAt"`
}

// SlashCommandPayload is what a command's URL receives.
type SlashCommandPayload struct {
	Type         string    `json:"type"`
	DeliveryID   uuid.UUID `json:"deliveryId"`
	Command      string    `json:"command"`
	Arguments    string    `json:"arguments"`
	ChannelID    uuid.UUID `json:"channelId"`
	ChannelName  string    `json:"channelName,omitempty"`
	UserID       uuid.UUID `json:"userId"`
	ThreadRootID uuid.UUID `json:"threadRootId,omitzero"`
	Visibility   string    `json:"visibility"`
}

// AnswerPayload is what an action URL receives: an answer to the buttons
// or form of an incoming webhook's message, or of a workflow's post.
type AnswerPayload struct {
	Type         string          `json:"type"`
	DeliveryID   uuid.UUID       `json:"deliveryId"`
	WebhookID    uuid.UUID       `json:"webhookId"`
	ChannelID    uuid.UUID       `json:"channelId"`
	MessageID    uuid.UUID       `json:"messageId"`
	ThreadRootID uuid.UUID       `json:"threadRootId,omitzero"`
	Answer       DeliveredAnswer `json:"answer"`
}

// DeliveredAnswer is one person's answer: who, the Button's action and
// the fields' values.
type DeliveredAnswer struct {
	UserID     uuid.UUID                  `json:"userId"`
	Action     string                     `json:"action"`
	Values     map[string]rich.FieldValue `json:"values"`
	AnsweredAt time.Time                  `json:"answeredAt"`
}

// ValuesOf is an answer's values as sent: an object, never null.
func ValuesOf(v map[string]rich.FieldValue) map[string]rich.FieldValue {
	if v == nil {
		return map[string]rich.FieldValue{}
	}
	return v
}
