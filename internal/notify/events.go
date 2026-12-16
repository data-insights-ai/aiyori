// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify

import (
	"encoding/json/v2"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// EventType names what changed, in the past tense.
type EventType string

// The events. The web app's realtime client maps them to the queries it
// refetches (web/src/realtime/).
const (
	// NotificationCreated reaches the recipient's topic.
	NotificationCreated EventType = "notification.created"
	// NotificationsRead reaches the recipient's topic, for their other tabs.
	NotificationsRead EventType = "notifications.read"
	// MessageAlerted reaches the recipient's topic: a direct message or a
	// thread reply they have not read yet tells them, without a stored
	// notification (Source.Kept). Web push hears it.
	MessageAlerted EventType = "message.alerted"
	// SettingsChanged reaches the person's topic, for their other tabs.
	SettingsChanged EventType = "notification-settings.changed"
	// NotificationChanged reaches the recipient's topic: what an entry
	// shows changed without news, as a reaction taken back, or the entry
	// went with its last reaction.
	NotificationChanged EventType = "notification.changed"
	// AvailabilityChanged: someone's do not disturb turned on or off. It goes
	// to the modules alone (identity.ServerTopic): the relay queues the
	// person's state, which their watchers hear (chat's presence).
	AvailabilityChanged EventType = "availability.changed"
)

// UserTopic is the realtime channel of one account. Its name is chat's
// too (internal/app checks that they agree).
func UserTopic(id uuid.UUID) string { return "user:" + id.String() }

// Event is a change that browsers should see; identifiers only.
type Event struct {
	Type           EventType
	Topic          string
	NotificationID uuid.UUID
	UserID         uuid.UUID
	// ChannelID, MessageID and ThreadRootID name the message of
	// MessageAlerted.
	ChannelID    uuid.UUID
	MessageID    uuid.UUID
	ThreadRootID uuid.UUID
}

// Payload is the event as the browser receives it:
// {"type":"notification.created","notificationId":"…"}.
func (e Event) Payload() ([]byte, error) {
	return json.Marshal(struct {
		Type           EventType `json:"type"`
		NotificationID uuid.UUID `json:"notificationId,omitzero"`
		UserID         uuid.UUID `json:"userId,omitzero"`
		ChannelID      uuid.UUID `json:"channelId,omitzero"`
		MessageID      uuid.UUID `json:"messageId,omitzero"`
		ThreadRootID   uuid.UUID `json:"threadRootId,omitzero"`
	}{e.Type, e.NotificationID, e.UserID, e.ChannelID, e.MessageID, e.ThreadRootID}, json.Deterministic(true))
}

// UserEvent is an event of type t on the person's own topic, which names
// nothing but them: their notifications changed.
func UserEvent(t EventType, userID uuid.UUID) Event {
	return Event{Type: t, Topic: UserTopic(userID)}
}

// Alerted is MessageAlerted for the person, about n's message.
func Alerted(n Notification) Event {
	return Event{Type: MessageAlerted, Topic: UserTopic(n.RecipientID), UserID: n.RecipientID,
		ChannelID: n.ChannelID, MessageID: n.MessageID, ThreadRootID: n.ThreadRootID}
}

// AvailabilityEvent is AvailabilityChanged of the person on
// identity.ServerTopic, which no browser hears: the relay queues their
// presence state for the replicas to send.
func AvailabilityEvent(userID uuid.UUID) Event {
	return Event{Type: AvailabilityChanged, Topic: identity.ServerTopic, UserID: userID}
}

// Emitted are the outbox events notify writes, each by the kind of topic
// of its one canonical copy (a topic's name up to its colon), which a
// module that hears one gets (module.CoreEvents).
var Emitted = map[EventType]string{
	NotificationCreated: "user", NotificationsRead: "user", NotificationChanged: "user", MessageAlerted: "user", SettingsChanged: "user",
	AvailabilityChanged: identity.ServerTopic,
}
