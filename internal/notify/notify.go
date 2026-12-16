// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package notify owns what reaches a person about the work of others: the
// notifications of their notification center, their preferences (a level,
// keywords, overrides and mute per conversation), do not disturb, and the
// inbox that gathers what needs them.
//
// Producers (chat for direct messages, thread replies and mentions,
// reminders, assistants) ask for notifications with a [Request] that they
// write into the outbox of their own transaction ([Topic]); the relay
// hands it to [Service.Deliver]. notify decides who is told and whether it
// alerts. It knows conversations by id only and asks the chat module
// through [Conversations] (README.md).
package notify

import (
	"regexp"
	"strings"
	"time"
	"unicode"
	"uuid"
)

// Source is what a notification is about, and the API's and the web
// app's name for it. notify's own are about a message; any other is its
// producer's name (internal/modules/reminders: reminder), which notify
// stores and reads past: what it needs of such a notification, the
// producer says in the request (Subject, Line, Asked).
type Source string

// notify's sources, of a message. A producer names one per recipient;
// notify adds keyword matches itself. A reaction is the one entry of a
// person about the reactions to their own message (reaction.go).
const (
	SourceMention     Source = "mention"
	SourceDirect      Source = "direct"
	SourceThreadReply Source = "threadReply"
	SourceKeyword     Source = "keyword"
	SourceReaction    Source = "reaction"
)

// sourceName is the form of a source: a short camelCase word, as the
// notifications' check holds it.
var sourceName = regexp.MustCompile(`^[a-z][A-Za-z]{0,39}$`)

// Valid reports whether s has the form of a source.
func (s Source) Valid() bool { return sourceName.MatchString(string(s)) }

// Kept reports whether a notification of s is stored. A direct message
// and a thread reply are not: chat's read positions say what of them is
// unread, and the inbox lists their conversations and threads from there;
// notify only alerts (MessageAlerted).
func (s Source) Kept() bool { return s != SourceDirect && s != SourceThreadReply }

// Subject is the thing a notification is about beyond a message, by its
// producer's kind and id: a group, a reminder, an action item. notify
// reads only whether there is one: such a notification is the subject's,
// so reading its message does not read it, deleting the message does not
// end it, and its producer ends it (Gone of its request). A client shows
// the subject by its kind.
type Subject struct {
	Kind string    `json:"kind"`
	ID   uuid.UUID `json:"id"`
}

// IsZero reports whether there is no subject.
func (s Subject) IsZero() bool { return s.Kind == "" }

// Line is what a push says of a notification of a producer's source, by
// language: en, de and es (formal). {place} stands for the name of the
// conversation. notify's sources have their lines in the delivery
// module.
type Line map[string]string

// Say is the line in the language, English when it has none, with place.
func (l Line) Say(language, place string) string {
	s, ok := l[language]
	if !ok {
		s = l["en"]
	}
	return strings.ReplaceAll(s, "{place}", place)
}

// maxLink bounds a Link's length.
const maxLink = 200

// ValidLink reports whether link may be a Request's Link: a plain path of
// the web app, starting with / but not // or /\ (which a browser takes for
// another host), so no scheme, without control characters, at most
// maxLink bytes. The notifications' check holds the same.
func ValidLink(link string) bool {
	if link == "" || len(link) > maxLink || link[0] != '/' || len(link) > 1 && (link[1] == '/' || link[1] == '\\') {
		return false
	}
	return !strings.ContainsFunc(link, unicode.IsControl)
}

// AnswerNews says what a notification of an assistant's answer is about:
// the answer waits for the person to confirm a tool call, or it failed.
// Other notifications have none.
type AnswerNews string

// The news of an assistant's answer.
const (
	AnswerWaiting AnswerNews = "waiting"
	AnswerFailed  AnswerNews = "failed"
)

// Silence is why a notification did not alert; empty when it did.
type Silence string

// The reasons a notification stays quiet.
const (
	SilencedByDND   Silence = "doNotDisturb"
	SilencedByMute  Silence = "muted"
	SilencedByLevel Silence = "level"
)

// Notification is one entry of a person's notification center. It names
// what happened and where, never text: a client fetches the message
// through chat, which checks that the person may read it.
type Notification struct {
	ID           uuid.UUID
	RecipientID  uuid.UUID
	RequestID    uuid.UUID
	Source       Source
	ChannelID    uuid.UUID
	MessageID    uuid.UUID
	ThreadRootID uuid.UUID
	ActorID      uuid.UUID
	CreatedAt    time.Time
	ReadAt       *time.Time
	Silenced     Silence
	// Answer is the news of a notification of an assistant.
	Answer AnswerNews
	// Subject is what it is about beyond a message (Request.Subject).
	Subject Subject
	// Line is what a push says of it, for a producer's source
	// (Request.Line).
	Line Line
	// Asked: the person asked for it (Request.Asked).
	Asked bool
	// Link is the page its push opens (Request.Link).
	Link string
	// Removed: it tells of the person's own removal (Request.Removed).
	Removed bool
	// Priority is the priority of the message it is about, as posted.
	Priority Priority
	// NewsAt is when an assistant's answer it is about closed
	// (Request.NewsAt), or for reactions when the newest it counts was
	// given; zero for any other.
	NewsAt time.Time
	// Reactions are what an entry of SourceReaction shows, as the person
	// may see them now; the inbox fills them when it lists one.
	Reactions Reacted
}

// Unread reports whether the person has not read it yet.
func (n Notification) Unread() bool { return n.ReadAt == nil }

// SeenBy reports whether reading s shows the person what n is about: a
// message in that conversation (a reply in that thread) up to s.UpTo,
// and for an assistant's answer, one that had closed when they read it.
// An answer that waits for the person goes on waiting, a notification
// about a subject is about that, not the reading of its message, and the
// reactions to the person's own message are news of others that reading
// the conversation does not show. The adapters' MarkSeen holds the same
// conditions.
func (n Notification) SeenBy(s Seen) bool {
	return n.Source != SourceReaction && n.RecipientID == s.UserID && n.ChannelID == s.ChannelID && n.ThreadRootID == s.ThreadRootID &&
		n.MessageID != (uuid.UUID{}) && n.MessageID.Compare(s.UpTo) <= 0 && n.Answer != AnswerWaiting &&
		(n.NewsAt.IsZero() || s.At.IsZero() || !n.NewsAt.After(s.At)) &&
		n.Subject.IsZero()
}

// Page is one page of a list and the cursor of the next one, which is the
// zero UUID after the last page.
type Page[T any] struct {
	Items []T
	Next  uuid.UUID
}
