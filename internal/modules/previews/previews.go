// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package previews is the link previews module
// (docs/adr/0017-shared-channels-and-link-previews.md,
// docs/adr/0018-feature-modules.md): it hears of every posted, edited
// and deleted message from the outbox relay, queues the first links of its
// text, fetches what their pages say of themselves under the egress rules
// and shows it with the message through chat's Previews port; chat never
// imports it.
package previews

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// MaxPreviews is how many links of a text get a preview: the first ones,
// distinct, in the order they stand.
const MaxPreviews = 3

// EventPreviewed tells a channel that a link preview of a message came or
// was removed; the client refetches the message as for an edit.
const EventPreviewed chat.EventType = "message.previewed"

// State is where a link's preview stands.
type State string

// The states. Pending ones are the queue; a removed one stays removed
// while the link stays in the text.
const (
	Pending State = "pending"
	Ready   State = "ready"
	Failed  State = "failed"
	Removed State = "removed"
)

// Due is a link whose preview is due, with what the worker needs to
// finish it.
type Due struct {
	MessageID    uuid.UUID
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
	Position     int
	URL          string
	// Attempts counts this one, from 1.
	Attempts int
	// Lease is when the claim ends: the outcome is stored only while it
	// holds.
	Lease time.Time
}

// ErrNoPreview: the page has nothing to show, or the egress rules or its
// answer refuse it for good; the link gets no preview and no retry.
var ErrNoPreview = errors.New("previews: no preview")

// Fetcher fetches what a link preview shows under the egress rules
// (docs/adr/0013-egress.md). status is the answer's, 0 when none came.
type Fetcher interface {
	Fetch(ctx context.Context, url string) (p chat.LinkPreview, status int, err error)
}

// Chat is what the module asks chat: whether the caller may take a part
// off a message, where a message's links come from (its author, an
// answer, its channel's switch), and a message's current text, through the body reader that gives nothing of
// an end-to-end encrypted channel (docs/adr/0006-end-to-end-encryption.md).
type Chat interface {
	Moderable(ctx context.Context, messageID uuid.UUID) (chat.Message, error)
	LinkSource(ctx context.Context, messageID uuid.UUID) (chat.LinkSource, error)
	Bodies(ctx context.Context, channelID uuid.UUID, messageIDs []uuid.UUID) (map[uuid.UUID]string, error)
}

// Message names a message whose text changed: what the outbox event of
// the change carries.
type Message struct {
	ID, ChannelID, ThreadRootID uuid.UUID
}

// ErrGone: the message a preview is stored for no longer exists.
var ErrGone = errors.New("previews: the message is gone")

// Workspace reads whether the workspace turned previews off.
type Workspace interface {
	Workspace(ctx context.Context) (identity.Workspace, error)
}

// People reads whether a person lets the links they post get previews
// (identity.Preferences.PreviewMyLinks).
type People interface {
	LinkPreviewsOf(ctx context.Context, userID uuid.UUID) (bool, error)
}

// Store keeps the previews.
type Store interface {
	// InTx runs fn in one transaction.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// Lock holds a message's lock until the transaction ends, so the jobs
	// of one message store one after the other; only inside InTx.
	Lock(ctx context.Context, messageID uuid.UUID) error
	// Replace makes links a message's previews, by position: a link it had
	// keeps its preview (or its removal), a new one is due at at, or
	// failed, never fetched, unless fetch; no links delete them. ErrGone
	// when the message no longer exists.
	Replace(ctx context.Context, m Message, links []string, at time.Time, fetch bool) error
	// Claim takes the oldest due preview of no busy channel, counts an
	// attempt and leases it until leaseUntil, skipping rows another worker
	// is claiming; ok is false when none is due.
	Claim(ctx context.Context, now, leaseUntil time.Time, busy []uuid.UUID) (d Due, ok bool, err error)
	// Finish stores an outcome while d's lease holds: ready with preview,
	// pending again at next, or failed. False when the lease was lost or
	// the row is gone.
	Finish(ctx context.Context, d Due, state State, preview chat.LinkPreview, next *time.Time) (bool, error)
	// Remove marks a preview removed and forgets what it showed; false
	// when there was none to remove.
	Remove(ctx context.Context, messageID uuid.UUID, position int) (bool, error)
	// Of returns the ready previews of those of ids that have any.
	Of(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.LinkPreview, error)
	// Emit writes a realtime event; only inside InTx.
	Emit(ctx context.Context, e chat.Event) error
}

// Ports are what the service is built on.
type Ports struct {
	Store     Store
	Fetcher   Fetcher
	Chat      Chat
	Workspace Workspace
	People    People
	// PublicURL is the workspace's own address, whose links get none.
	PublicURL string
	// Wake tells the worker that previews are due now.
	Wake func()
	Now  func() time.Time
}

// Service queues, fetches and shows link previews.
type Service struct {
	p       Ports
	ownHost string
}

var _ chat.Previews = (*Service)(nil)

// NewService builds the service on p.
func NewService(p Ports) *Service {
	s := &Service{p: p}
	if u, err := url.Parse(p.PublicURL); err == nil {
		s.ownHost = strings.ToLower(u.Hostname())
	}
	if s.p.Now == nil {
		s.p.Now = time.Now
	}
	if s.p.Wake == nil {
		s.p.Wake = func() {}
	}
	return s
}

// Of implements chat.Previews.
func (s *Service) Of(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.LinkPreview, error) {
	return s.p.Store.Of(ctx, ids)
}

// Remove takes a link's preview off a message, for its author and the
// channel's owners and admins; it stays off while the link stays in the
// text. One that is absent changes nothing.
func (s *Service) Remove(ctx context.Context, messageID uuid.UUID, position int) error {
	m, err := s.p.Chat.Moderable(ctx, messageID)
	if err != nil {
		return err
	}
	if position < 0 || position >= MaxPreviews {
		return fmt.Errorf("%w: position: 0 to %d", chat.ErrInvalidInput, MaxPreviews-1)
	}
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		removed, err := tx.Remove(ctx, messageID, position)
		if err != nil || !removed {
			return err
		}
		return tx.Emit(ctx, previewed(m.ChannelID, m.ID, m.ThreadRootID))
	})
}

// fetching reports whether the new links of a message are fetched: the
// workspace, its channel and its author all let them (the organization
// wins over the channel, the channel over the person), and it is no
// assistant's answer. Each switch is read when a link is stored and again
// when it is fetched, so one turned off stops what is queued; one turned on
// again fetches nothing stored before (Replace keeps the failed rows).
func (s *Service) fetching(ctx context.Context, src chat.LinkSource) (bool, error) {
	if src.Answer || !src.ChannelPreviews || src.NoPreviews {
		return false, nil
	}
	w, err := s.p.Workspace.Workspace(ctx)
	if err != nil {
		return false, fmt.Errorf("read the workspace rules: %w", err)
	}
	if !w.LinkPreviews {
		return false, nil
	}
	on, err := s.p.People.LinkPreviewsOf(ctx, src.AuthorID)
	if err != nil {
		return false, fmt.Errorf("read the author's preferences: %w", err)
	}
	return on, nil
}

// fetches reports fetching for a message by its id.
func (s *Service) fetches(ctx context.Context, messageID uuid.UUID) (bool, error) {
	src, err := s.p.Chat.LinkSource(ctx, messageID)
	if err != nil {
		return false, err
	}
	return s.fetching(ctx, src)
}

// previewed is EventPreviewed on the message's channel.
func previewed(channelID, messageID, threadRootID uuid.UUID) chat.Event {
	return chat.Event{Type: EventPreviewed, Topic: chat.ChannelTopic(channelID), ChannelID: channelID, MessageID: messageID, ThreadRootID: threadRootID}
}
