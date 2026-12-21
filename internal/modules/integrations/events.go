// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations

import (
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
)

// EventType names what changed, in the past tense.
type EventType string

// The events, on chat's realtime channels; the web app maps them to the
// queries it refetches (web/src/realtime/events.ts).
const (
	// WebhooksChanged: a channel's webhooks were created, changed or deleted.
	WebhooksChanged EventType = "webhooks.changed"
	// DeliveryUpdated: a delivery of an outgoing webhook changed its status.
	DeliveryUpdated EventType = "delivery.updated"
	// AccountWebhookChanged: a service account's webhook was created,
	// changed or deleted; to its owner, or to the admins for the
	// workspace's account (AccountTopic).
	AccountWebhookChanged EventType = "account_webhook.changed"
	// CommandsChanged: the registered slash commands changed
	// (module.SlashCommandsChanged).
	CommandsChanged EventType = module.SlashCommandsChanged
)

// Event is a change for other browsers, with identifiers only
// (docs/explanation/architecture.md, Realtime).
type Event struct {
	Type      EventType
	Topic     string
	ChannelID uuid.UUID
	WebhookID uuid.UUID
	AccountID uuid.UUID
	// UserID names the agent of RuntimeEvent, as the directory's events
	// name an account.
	UserID uuid.UUID
	// WorkflowID, ReceivedID and DeliveryID name a workflow's webhook body
	// and call (WebhookReceived, CallSettled).
	WorkflowID uuid.UUID
	ReceivedID uuid.UUID
	DeliveryID uuid.UUID
}

// RuntimeEvent tells everyone signed in, on the directory, that the
// account's runtime may have changed with its webhook added or removed
// (invocations.EventRuntimeChanged, ADR 0040): other people's badges and
// mention lists refetch it.
func RuntimeEvent(accountID uuid.UUID) Event {
	return Event{Type: EventType(invocations.EventRuntimeChanged), Topic: identity.DirectoryTopic, UserID: accountID}
}

// WebhooksEvent tells the channel's browsers that its webhooks changed.
func WebhooksEvent(channelID uuid.UUID) Event {
	return Event{Type: WebhooksChanged, Topic: chat.ChannelTopic(channelID), ChannelID: channelID}
}

// DeliveryEvent tells the channel's browsers that a delivery changed its status.
func DeliveryEvent(d Delivery) Event {
	return Event{Type: DeliveryUpdated, Topic: chat.ChannelTopic(d.ChannelID), ChannelID: d.ChannelID, WebhookID: d.IntegrationID}
}

// AccountTopic is where the news of a service account's webhook goes:
// its owner's own topic, or the admins' for the workspace's account,
// who manage it. Never a conversation's, whose members are not to learn
// of a tool that reads along.
func AccountTopic(account identity.User) string {
	if account.OwnerID != nil {
		return chat.UserTopic(*account.OwnerID)
	}
	return identity.AdminsTopic
}

// AccountWebhookEvent tells who manages the account that its webhook
// changed.
func AccountWebhookEvent(account identity.User) Event {
	return Event{Type: AccountWebhookChanged, Topic: AccountTopic(account), AccountID: account.ID}
}

// AccountDeliveryEvent tells who manages the account that a delivery of
// its webhook changed its status.
func AccountDeliveryEvent(account identity.User, d Delivery) Event {
	return Event{Type: DeliveryUpdated, Topic: AccountTopic(account), WebhookID: d.IntegrationID, AccountID: account.ID}
}

// ReceivedEvent tells the workflows module that a webhook trigger took r.
func ReceivedEvent(r Received) Event {
	return Event{Type: WebhookReceived, Topic: identity.ServerTopic, WorkflowID: r.WorkflowID, ReceivedID: r.ID}
}

// SettledEvent tells the workflows module that the call d ended.
func SettledEvent(i Integration, d Delivery) Event {
	return Event{Type: CallSettled, Topic: identity.ServerTopic, WorkflowID: i.WorkflowID, DeliveryID: d.ID}
}

// CommandsEvent goes to everyone signed in: every composer's menu lists
// the commands.
func CommandsEvent() Event { return Event{Type: CommandsChanged, Topic: publicTopic} }

// Payload is the event as the browser receives it:
// {"type":"delivery.updated","channelId":"…","webhookId":"…"}.
func (e Event) Payload() ([]byte, error) {
	out := map[string]string{"type": string(e.Type)}
	for key, id := range map[string]uuid.UUID{"channelId": e.ChannelID, "webhookId": e.WebhookID, "accountId": e.AccountID, "userId": e.UserID,
		"workflowId": e.WorkflowID, "receivedId": e.ReceivedID, "deliveryId": e.DeliveryID,
	} {
		if id != (uuid.UUID{}) {
			out[key] = id.String()
		}
	}
	return json.Marshal(out, json.Deterministic(true))
}

// publicTopic is the realtime channel everyone signed in follows.
const publicTopic = chat.PublicChannels
