// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages

import (
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Place is where a message goes: a channel, or the thread of one of its
// messages (ThreadRootID not zero).
type Place struct {
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
}

// State is where a scheduled message stands. A sent one is gone: the
// message is in its channel.
type State string

// The states.
const (
	StateScheduled State = "scheduled"
	StateFailed    State = "failed"
)

// Failure says why a scheduled message was not sent.
type Failure string

// The reasons. They are checked at the time of sending, as a post now
// would be.
const (
	// FailureAccessLost: the author no longer is a member who may post
	// there, or the channel is gone.
	FailureAccessLost Failure = "access_lost"
	// FailureAccountDisabled: the author's account is disabled.
	FailureAccountDisabled Failure = "account_disabled"
	// FailureChannelArchived: the channel takes no more messages.
	FailureChannelArchived Failure = "channel_archived"
	// FailureRecipientDeactivated: every other member of the direct
	// conversation is deactivated, which keeps it read-only.
	FailureRecipientDeactivated Failure = "recipient_deactivated"
	// FailureThreadUnavailable: the thread's first message was deleted.
	FailureThreadUnavailable Failure = "thread_unavailable"
	// FailureNotifyAllRefused: the text mentions @channel or @here, which
	// the author may no longer send there (the channel grew past the
	// limit for members, or they are no longer its owner). Its text is
	// kept, to edit and send again.
	FailureNotifyAllRefused Failure = "notify_all_refused"
	// FailureNotPoster: the channel became an announcement channel, or
	// its posters changed, and the author may no longer post the message
	// there (a reply, once readers may not reply).
	FailureNotPoster Failure = "not_poster"
	// FailureFilesUnavailable: one of its files was deleted, or purged a
	// day after a failed send.
	FailureFilesUnavailable Failure = "files_unavailable"
)

// Scheduled is a message to be posted as its author at SendAt.
type Scheduled struct {
	ID     uuid.UUID
	UserID uuid.UUID
	// KeyID is the API key it was scheduled with, the zero UUID for a
	// browser session. It is posted with what that key may do then.
	KeyID uuid.UUID
	Place
	AlsoInChannel bool
	// Priority is what the message is posted with.
	Priority chat.Priority
	Markdown string
	// AttachmentIDs are the author's uploads it posts with; chat keeps
	// them from its purge until SendAt (Uploads).
	AttachmentIDs []uuid.UUID
	SendAt        time.Time
	State         State
	Failure       Failure
	// MessageID is the id the current send attempt posts with; set from
	// the claim until the outcome is stored. ClaimedUntil is when another
	// instance may retry that attempt.
	MessageID    uuid.UUID
	ClaimedUntil time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Sending reports whether a send attempt may be under way; such a message
// cannot change until its outcome is known.
func (m Scheduled) Sending() bool { return m.MessageID != uuid.UUID{} }
