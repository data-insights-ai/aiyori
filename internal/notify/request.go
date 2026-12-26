// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify

import (
	"crypto/sha256"
	"encoding/json/v2"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The outbox message types of a [Request], a [Seen] and a [Gone].
const (
	RequestType = "notify.request"
	SeenType    = "notify.seen"
	GoneType    = "notify.gone"
)

// Message is what a producer writes into its outbox for notify: a
// [Request], a [Seen] or a [Gone]. Its payload holds identifiers only;
// Key is the entry's routing key, the order it keeps (Key).
type Message interface {
	Type() string
	Payload() ([]byte, error)
	Key() string
}

// Recipient is a person a request names and why. A person named twice is
// told once, for the first naming.
type Recipient struct {
	UserID uuid.UUID `json:"userId"`
	Source Source    `json:"source"`
}

// Request asks notify to tell people about one thing that happened: a
// message (ChannelID, MessageID, ThreadRootID when it is a reply), a due
// reminder, an assistant's failed answer. The actor is never told. Keywords asks
// notify to tell the conversation's other members whose keywords the
// message's text matches.
type Request struct {
	// ID makes delivery idempotent: a request reaches each recipient once.
	ID           uuid.UUID   `json:"id"`
	ChannelID    uuid.UUID   `json:"channelId,omitzero"`
	MessageID    uuid.UUID   `json:"messageId,omitzero"`
	ThreadRootID uuid.UUID   `json:"threadRootId,omitzero"`
	ActorID      uuid.UUID   `json:"actorId,omitzero"`
	Recipients   []Recipient `json:"recipients,omitempty"`
	Keywords     bool        `json:"keywords,omitzero"`
	// Answer is the news of an assistant's answer it is about: waiting or
	// failed.
	Answer AnswerNews `json:"answer,omitzero"`
	// Priority is the priority of the message it is about, as posted;
	// empty for a standard one.
	Priority Priority `json:"priority,omitzero"`
	// Subject is what it is about beyond a message, for a producer's
	// source: the linked group a membership changed through, the reminder
	// that is due (Subject).
	Subject Subject `json:"subject,omitzero"`
	// Line is what a push says of it, for a producer's source; notify's
	// own have theirs in the delivery module. Fixed texts of the producer,
	// never anything a person wrote.
	Line Line `json:"line,omitempty"`
	// Asked: the person asked for it themselves (a reminder they set), so
	// neither a muted conversation nor a level of nothing holds it back,
	// only do not disturb.
	Asked bool `json:"asked,omitzero"`
	// Link is the page of the web app a push opens when it is about no
	// message or conversation, for a producer's source (/reminders); the
	// inbox when empty. One not ValidLink is refused: the notification
	// goes without it.
	Link string `json:"link,omitzero"`
	// Removed: it tells the person of their own removal from the
	// conversation (a linked group took them out, their link went), so it
	// reaches them while their account is enabled though they may no longer
	// read it. Any other notification of a conversation reaches only who
	// may read it.
	Removed bool `json:"removed,omitzero"`
	// NewsAt is when the message became news, for an assistant's answer
	// that closed: it was posted empty, so a reading before then did not
	// show it (Notification.SeenBy). Zero for any other message.
	NewsAt time.Time `json:"newsAt,omitzero"`
	// Skip are people another request tells about the same message (its
	// mentions); this one tells them nothing, a keyword match included.
	Skip []uuid.UUID `json:"skip,omitempty"`
}

// NewRequest returns a request with a fresh id.
func NewRequest() Request { return Request{ID: uuid.NewV7()} }

// DerivedID is the same id for the same message, purpose and person, so a
// request a producer may make again (a mention added by an edit, and by a
// later edit once more) reaches the person once. It is a version 8 UUID
// of the inputs' SHA-256, in no order, so never the id of a message
// (chat.MessageIDAt).
func DerivedID(messageID uuid.UUID, purpose string, userID uuid.UUID) uuid.UUID {
	sum := sha256.Sum256(slices.Concat(messageID[:], []byte(purpose), userID[:]))
	var id uuid.UUID
	copy(id[:], sum[:16])
	id[6] = id[6]&0x0f | 0x80
	id[8] = id[8]&0x3f | 0x80
	return id
}

// Type implements Message.
func (Request) Type() string { return RequestType }

// Payload implements Message.
func (r Request) Payload() ([]byte, error) { return json.Marshal(r, json.Deterministic(true)) }

// Key implements Message: a request about a conversation is ordered with
// the conversation's other requests and the Gones that settle them, one
// without with its one recipient's (a skill proposal and its Gone). Every
// producer names one recipient per request that has no conversation.
func (r Request) Key() string {
	switch {
	case r.ChannelID != (uuid.UUID{}):
		return conversationKey(r.ChannelID)
	case len(r.Recipients) == 1:
		return personKey(r.Recipients[0].UserID)
	}
	return outbox.Notify + ":request:" + r.ID.String()
}

// Seen says a person has read a conversation up to a message: their
// notifications about it and older messages shown there are read. With a
// ThreadRootID it is the thread read up to a reply, and the notifications
// about its replies up to that one are read.
type Seen struct {
	UserID       uuid.UUID `json:"userId"`
	ChannelID    uuid.UUID `json:"channelId"`
	ThreadRootID uuid.UUID `json:"threadRootId,omitzero"`
	UpTo         uuid.UUID `json:"upTo"`
	// At is when they read it: an answer with news after At stays unread.
	// Zero, as deliver sends from chat's read states, counts as the time
	// the reading is marked.
	At time.Time `json:"at,omitzero"`
}

// Type implements Message.
func (Seen) Type() string { return SeenType }

// Payload implements Message.
func (s Seen) Payload() ([]byte, error) { return json.Marshal(s, json.Deterministic(true)) }

// Key implements Message: a person's readings of a conversation in their
// order, apart from everyone else's, which a busy conversation has many
// of. A reading delivered before a request about a message it showed
// still marks that notification read (deliver's readMeanwhile).
func (s Seen) Key() string { return personKey(s.UserID) + ":" + conversationKey(s.ChannelID) }

// Gone says that notifications lead nowhere any more: those about a
// deleted message (MessageID), a person's about a conversation they left
// or were removed from (UserID and ChannelID), or a person's of one
// request that is settled (UserID and RequestID: a reminder done, deleted
// or snoozed). They are marked read, so neither the bell nor the inbox
// shows them as waiting.
type Gone struct {
	MessageID uuid.UUID `json:"messageId,omitzero"`
	UserID    uuid.UUID `json:"userId,omitzero"`
	// ChannelID is also, beside MessageID, the conversation the message
	// was in and, beside RequestID, the ChannelID of that request, so the
	// Gone is delivered after the requests it settles (Key).
	ChannelID uuid.UUID `json:"channelId,omitzero"`
	RequestID uuid.UUID `json:"requestId,omitzero"`
}

// Ends reports whether g ends n: a deleted message the notifications
// about it, but not one about a subject, which outlives its message and
// which its producer ends by its request; a person's leaving a
// conversation every notification of theirs there, but not news about a
// subject and no message, as that a group took them in or out, which is
// about the membership itself. The adapters' MarkGone holds the same conditions.
func (g Gone) Ends(n Notification) bool {
	switch {
	case g.MessageID != (uuid.UUID{}):
		return n.MessageID == g.MessageID && n.Subject.IsZero()
	case g.RequestID != (uuid.UUID{}):
		return n.RecipientID == g.UserID && n.RequestID == g.RequestID
	}
	return n.RecipientID == g.UserID && n.ChannelID == g.ChannelID && (n.MessageID != (uuid.UUID{}) || n.Subject.IsZero())
}

// Type implements Message.
func (Gone) Type() string { return GoneType }

// Payload implements Message.
func (g Gone) Payload() ([]byte, error) { return json.Marshal(g, json.Deterministic(true)) }

// Key implements Message: the key of the requests it settles, so it goes
// out after them. A request about a conversation is keyed by it, one
// without by its one recipient; a Gone of one request carries that
// request's ChannelID, so both derive the same key.
func (g Gone) Key() string {
	switch {
	case g.ChannelID != (uuid.UUID{}):
		return conversationKey(g.ChannelID)
	case g.RequestID != (uuid.UUID{}):
		return personKey(g.UserID)
	}
	return outbox.Notify + ":message:" + g.MessageID.String()
}

// conversationKey and personKey are the routing keys of notify's entries:
// the relay publishes those of one key in their order and different keys
// at once. Not a realtime topic's name (channel:<id>, user:<id>), which
// chat's outbox would take for its own.
func conversationKey(id uuid.UUID) string { return outbox.Notify + ":conversation:" + id.String() }

func personKey(id uuid.UUID) string { return outbox.Notify + ":person:" + id.String() }

// Decode reads a message of the outbox back.
func Decode(messageType string, payload []byte) (Message, error) {
	switch messageType {
	case RequestType:
		return decodeAs[Request](payload)
	case SeenType:
		return decodeAs[Seen](payload)
	case GoneType:
		return decodeAs[Gone](payload)
	}
	return nil, fmt.Errorf("notify: unknown message type %q", messageType)
}

func decodeAs[T interface {
	Request | Seen | Gone
	Message
}](payload []byte) (Message, error) {
	var out T
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("notify: decode %T: %w", out, err)
	}
	return out, nil
}

// Priority is a message's priority as chat's messages carry it: important
// or urgent, empty for standard. It changes how a notification shows and
// how urgently a push goes, not who is told.
type Priority string

// The priorities besides standard.
const (
	PriorityImportant Priority = "important"
	PriorityUrgent    Priority = "urgent"
)
