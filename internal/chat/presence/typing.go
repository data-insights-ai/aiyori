// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package presence

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Typing tells a channel's readers that the caller, a member, is typing
// there, or in the thread of threadRootID. The event goes out at once and
// is not stored. Within the typing interval of the last one in this
// channel it publishes nothing, so a busy writer sends one event per
// interval, not one per key.
func (s *Service) Typing(ctx context.Context, channelID, threadRootID uuid.UUID) error {
	// Access first: a channel outside the caller's reach is 404 whether or
	// not presence is configured.
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return err
	}
	if err := s.tracked(); err != nil {
		return err
	}
	if !a.Joined() {
		return chat.ErrForbidden
	}
	if err := s.k.Postable(ctx, a, chat.ActOf(threadRootID, false)); err != nil {
		return err
	}
	if threadRootID != (uuid.UUID{}) {
		if err := s.typingThread(ctx, channelID, threadRootID); err != nil {
			return err
		}
	}
	tell, err := s.shown(ctx, a, "typing", s.times.typing)
	if err != nil || !tell {
		return err
	}
	ev := chat.ChannelEvent(chat.TypingStarted, channelID)
	ev.UserID = a.Caller.UserID
	ev.ThreadRootID = threadRootID
	return s.publisher.Publish(ctx, ev)
}

// Tell sends a module's event of what the caller, a member, does in the
// conversation just now (where their caret is in a document) to its
// readers, by typing's rules: at once, not stored, at most once per every
// for the same key, and to nobody where typing shows nobody.
func (s *Service) Tell(ctx context.Context, channelID uuid.UUID, key string, every time.Duration, payload []byte) error {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return err
	}
	if err := s.tracked(); err != nil {
		return err
	}
	if !a.Joined() {
		return chat.ErrForbidden
	}
	tell, err := s.shown(ctx, a, key, every)
	if err != nil || !tell {
		return err
	}
	return s.publisher.Send(ctx, chat.ChannelTopic(channelID), payload)
}

// shown reports whether the conversation's readers are to see now what
// the caller of a does there, once per every for the same key.
func (s *Service) shown(ctx context.Context, a chat.Access, key string, every time.Duration) (bool, error) {
	channelID := a.Channel.ID
	// A large conversation (chat.LargeFrom) shows nobody typing, as Teams
	// does above 20 people: it would be one frame to every reader for each
	// writer. The call still succeeds, so a client needs no rule of its own.
	large, err := s.store.Large(ctx, channelID)
	if err != nil {
		return false, fmt.Errorf("conversation size: %w", err)
	}
	if large {
		return false, nil
	}
	// Typing would show someone who appears offline as active; they type
	// unseen, and the call still succeeds so nothing tells them apart.
	hidden, err := s.appearingOffline(ctx, []uuid.UUID{a.Caller.UserID})
	if err != nil || len(hidden) > 0 {
		return false, err
	}
	ok, err := s.live.Allow(ctx, key+":"+a.Caller.UserID.String()+":"+channelID.String(), every)
	if err != nil {
		return false, fmt.Errorf("%s interval: %w", key, err)
	}
	return ok, nil
}

// typingThread checks that a thread exists in the channel to type in.
func (s *Service) typingThread(ctx context.Context, channelID, rootID uuid.UUID) error {
	root, err := s.k.Store().MessageByID(ctx, rootID)
	if err != nil && !errors.Is(err, chat.ErrNotFound) {
		return fmt.Errorf("thread root: %w", err)
	}
	if err != nil || root.ChannelID != channelID || root.Reply() || root.Deleted() {
		return fmt.Errorf("%w: threadRootId: not a thread of this channel", chat.ErrInvalidInput)
	}
	return nil
}
