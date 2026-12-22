// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetings

import (
	"context"
	"time"
	"uuid"
)

// FollowedCall is a call started with /meet in a channel whose
// transcripts come into that channel: the person's connection at the
// tool reads them, the app's account posts them. Subscription is the
// tool's subscription to the call's events, until ExpiresAt; DueAt is
// when the worker next subscribes or renews it, FollowUntil when the
// call is followed no more. KeyID is the API key that started it (zero
// for a browser session); the summary does no more than it may.
type FollowedCall struct {
	ID     uuid.UUID
	UserID uuid.UUID
	Tool   Tool
	// Account is the person's account at the tool the call was
	// created with, which follows it; empty for any of theirs.
	Account      string
	ChannelID    uuid.UUID
	KeyID        uuid.UUID
	Space        string
	Title        string
	Subscription string
	ExpiresAt    *time.Time
	DueAt        time.Time
	FollowUntil  time.Time
	CreatedAt    time.Time
}

// CallImport is one transcript of a followed call: the queue and its
// log, without content. MessageID is fixed at the first attempt, so a
// retry posts the transcript once.
type CallImport struct {
	ID            uuid.UUID
	CallID        uuid.UUID
	Transcript    string
	Status        ImportStatus
	Attempts      int
	Error         string
	MessageID     uuid.UUID
	NextAttemptAt *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Subscription is a tool's subscription to a call's events: its name
// and when it lapses unless renewed.
type Subscription struct {
	Name    string
	Expires time.Time
}

// Follower is a Provider whose calls' transcripts come into channels
// (internal/google answers it for Google Meet): a subscription to a
// call's events, delivered to the topic, renewed before it lapses, and
// the transcript an event names, read with the person's own grant.
type Follower interface {
	// FollowScope is the scope a person's grant needs beside the
	// Provider's for the transcripts; a sign-in with the installation's
	// app asks for it while they come in (Service.CallScopes).
	FollowScope() string
	// CheckPush checks where the tool's events come in, as its admin
	// entered it (both fields set, trimmed); ErrInvalidInput naming the
	// field that is not of the tool's kind.
	CheckPush(p Push) error
	// Subscribe subscribes to the transcripts of the call at space,
	// delivered to topic; one that exists already is returned.
	Subscribe(ctx context.Context, as Actor, space, topic string) (Subscription, error)
	// Renew extends a subscription as far as the tool allows.
	Renew(ctx context.Context, as Actor, name string) (Subscription, error)
	// CallTranscript reads a transcript of the call at space, the first
	// meeting held there; ErrOtherMeeting when it is of a later one or of
	// another call.
	CallTranscript(ctx context.Context, as Actor, space, transcript string) (Transcript, error)
}

// FollowerOf is tool's Follower; false for a tool whose calls'
// transcripts do not come in.
func (s *Service) FollowerOf(tool Tool) (Follower, bool) {
	f, ok := s.Providers[tool].(Follower)
	return f, ok
}

// Push is where a tool's events reach Aiyori: the Pub/Sub topic its
// subscriptions publish to and the service account the topic's push
// subscription signs its requests as.
type Push struct {
	Topic   string
	Account string
}

// CallStore keeps the followed calls and their transcripts; Store has it.
type CallStore interface {
	// CallSettings are a call provider's; ErrNotFound for none.
	CallSettings(ctx context.Context, tool Tool) (CallSettings, error)
	// PutCallSettings stores c in place of its tool's, keeping the
	// account that posts its transcripts.
	PutCallSettings(ctx context.Context, c CallSettings) error
	// SetCallAccount stores the account that posts the tool's calls'
	// transcripts, unless it has one, and returns the one it has.
	SetCallAccount(ctx context.Context, tool Tool, accountID uuid.UUID) (uuid.UUID, error)
	// SystemAccountsAmong are those of ids that feeds or the tools' calls
	// post as, in no order (ADR 0040: system accounts, no agents).
	SystemAccountsAmong(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	// DeleteCallSettings removes a call provider's; none is no error.
	DeleteCallSettings(ctx context.Context, tool Tool) error
	// InsertCall stores a followed call; false when its space is followed.
	InsertCall(ctx context.Context, c FollowedCall) (bool, error)
	// CallBySpace is the followed call at a tool's space; ErrNotFound for none.
	CallBySpace(ctx context.Context, tool Tool, space string) (FollowedCall, error)
	// CallBySubscription is the followed call whose subscription is name;
	// ErrNotFound for none.
	CallBySubscription(ctx context.Context, tool Tool, name string) (FollowedCall, error)
	// CallByID is a followed call; ErrNotFound for none.
	CallByID(ctx context.Context, id uuid.UUID) (FollowedCall, error)
	// CallsDue lists up to limit calls still followed at now whose
	// subscription is due, the oldest due first.
	CallsDue(ctx context.Context, now time.Time, limit int) ([]FollowedCall, error)
	// CallsOf lists a person's followed calls.
	CallsOf(ctx context.Context, userID uuid.UUID) ([]FollowedCall, error)
	// DeleteCallsOf removes a person's calls, for their erasure.
	DeleteCallsOf(ctx context.Context, userID uuid.UUID) error
	// SetCallSubscription stores a call's subscription and when it is due.
	SetCallSubscription(ctx context.Context, id uuid.UUID, sub Subscription, due time.Time) error
	// DelayCall sets when a call is due again, after a failed attempt.
	DelayCall(ctx context.Context, id uuid.UUID, due time.Time) error
	// DeleteCall stops following a call; its imports go with it.
	DeleteCall(ctx context.Context, id uuid.UUID) error
	// DeleteCallsAt stops following every call at a tool.
	DeleteCallsAt(ctx context.Context, tool Tool) error
	// DeleteCallsBefore removes the calls followed until before t, with
	// their imports.
	DeleteCallsBefore(ctx context.Context, t time.Time) (int64, error)
	// InsertCallImport queues a transcript of a call; false when it was
	// queued before; ErrNotFound when the call is gone.
	InsertCallImport(ctx context.Context, i CallImport) (bool, error)
	// ClaimDueCallImport is ClaimDueImport for the calls' imports.
	ClaimDueCallImport(ctx context.Context, now, leaseUntil time.Time, messageID uuid.UUID) (CallImport, bool, error)
	// FinishCallImport is FinishImport for the calls' imports.
	FinishCallImport(ctx context.Context, i CallImport, lease time.Time) error
}

// CallEvent is a tool's announcement of a call's transcript: the call's
// space, the subscription that delivered it (either may be missing, not
// both) and the transcript's name.
type CallEvent struct {
	Tool         Tool
	Space        string
	Subscription string
	Transcript   string
}
