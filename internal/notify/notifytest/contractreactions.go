// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notifytest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/fanout"
)

// reactionEntry is an unread entry of recipient about reactions in channel.
func reactionEntry(recipient, channel uuid.UUID) notify.Notification {
	n := note(recipient, channel, notify.SourceReaction)
	n.RequestID, n.ActorID, n.NewsAt = notify.ReactionRequestID(n.MessageID, recipient), uuid.NewV7(), now
	return n
}

func reactionsListed(t *testing.T, s Stores) {
	ctx := t.Context()
	ada, channel, other, thread := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	entry := func(channel uuid.UUID) notify.Notification { return reactionEntry(ada, channel) }
	inChannel, inThread, elsewhere, mention := entry(channel), entry(channel), entry(other), note(ada, channel, notify.SourceMention)
	inThread.ThreadRootID = thread
	insertNotes(t, s, inChannel, inThread, elsewhere, mention)
	if n, err := s.UnreadCount(ctx, ada); err != nil || n != 1 {
		t.Errorf("counted: %d, %v; want the mention alone", n, err)
	}
	if list, err := s.UnreadOf(ctx, ada, true, 10); err != nil || !slices.Equal(noteIDs(list), []uuid.UUID{elsewhere.ID, inThread.ID, inChannel.ID}) {
		t.Errorf("the unread reactions, newest first: %+v, %v", list, err)
	}
	if list, err := s.UnreadOf(ctx, ada, false, 10); err != nil || !slices.Equal(noteIDs(list), []uuid.UUID{mention.ID}) {
		t.Errorf("the others: %+v, %v", list, err)
	}
	if list, _ := s.UnreadOf(ctx, ada, true, 1); !slices.Equal(noteIDs(list), []uuid.UUID{elsewhere.ID}) {
		t.Errorf("their own limit: %+v", list)
	}
	if n, err := s.MarkSeen(ctx, notify.Seen{UserID: ada, ChannelID: channel, UpTo: uuid.Max()}, now); err != nil || n != 1 {
		t.Errorf("reading the conversation: %d, %v; want the mention alone", n, err)
	}
	if n, err := s.MarkSeen(ctx, notify.Seen{UserID: ada, ChannelID: channel, ThreadRootID: thread, UpTo: uuid.Max()}, now); err != nil || n != 0 {
		t.Errorf("reading the thread: %d, %v; want none", n, err)
	}
	// Marking a conversation or a thread done leaves its reactions as
	// reading it does: Activity marks a reaction by its id, so one that
	// came after the person's list stays.
	for _, filter := range []notify.Filter{{ChannelID: channel}, {ThreadRootID: thread}, {ChannelID: channel, ThreadRootID: thread}} {
		n, err := s.MarkAllRead(ctx, ada, filter, now)
		if err != nil || n != 0 {
			t.Errorf("all of %+v read: %d, %v; want no reaction", filter, n, err)
		}
	}
	n, err := s.MarkAllRead(ctx, ada, notify.Filter{}, now)
	if err != nil || n != 3 {
		t.Errorf("all read: %d, %v; want every reaction", n, err)
	}
}

func reactionsChanged(t *testing.T, s Stores) {
	ctx := t.Context()
	ada, channel, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	inChannel, inThread, elsewhere, mention := reactionEntry(ada, channel), reactionEntry(ada, channel), reactionEntry(ada, other),
		note(ada, channel, notify.SourceMention)
	insertNotes(t, s, inChannel, inThread, elsewhere, mention)
	newest := uuid.NewV7()
	err := s.InTx(ctx, func(ctx context.Context, tx notify.Store) error {
		own := tx.(fanout.Store)
		if err := own.LockRequest(ctx, inChannel.RequestID); err != nil {
			return err
		}
		return own.SetActor(ctx, inChannel.ID, newest)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.RequestNotification(ctx, ada, inChannel.RequestID); err != nil || got.ActorID != newest || !got.Unread() {
		t.Errorf("a new actor: %+v, %v", got, err)
	}
	if _, err := s.RequestNotification(ctx, uuid.NewV7(), inChannel.RequestID); !errors.Is(err, notify.ErrNotFound) {
		t.Errorf("another's: %v", err)
	}
	if n, err := s.DeleteReactionEntries(ctx, ada, other); err != nil || n != 1 {
		t.Errorf("of one conversation: %d, %v", n, err)
	}
	if n, err := s.DeleteReactionEntries(ctx, ada, uuid.UUID{}); err != nil || n != 2 {
		t.Errorf("all: %d, %v", n, err)
	}
	if err := s.DeleteNotification(ctx, mention.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Notification(ctx, mention.ID); !errors.Is(err, notify.ErrNotFound) {
		t.Errorf("deleted: %v", err)
	}
}
