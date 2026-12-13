// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading

import (
	"cmp"
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// FollowMentioned makes each newly mentioned person follow the thread the
// message starts or replies in, keeping a read position they have, also
// one who had unfollowed it. A mention of the whole channel makes nobody
// follow: that would be a row per member.
func FollowMentioned(ctx context.Context, tx chat.Store, m chat.Message, people []uuid.UUID) error {
	root := cmp.Or(m.ThreadRootID, m.ID)
	for _, id := range people {
		if err := tx.FollowMentioned(ctx, root, id); err != nil {
			return err
		}
	}
	return nil
}

// Follow makes a reply's author follow its thread, read up to the reply,
// also after they had unfollowed it, and the author of the thread's first
// message follow it too, unless they unfollowed it: someone else's reply
// does not bring them back.
func Follow(ctx context.Context, tx chat.Store, root, reply chat.Message) error {
	if err := tx.FollowThread(ctx, root.ID, reply.AuthorID, reply.ID, true); err != nil {
		return err
	}
	if root.AuthorID == reply.AuthorID {
		return nil
	}
	return tx.FollowThread(ctx, root.ID, root.AuthorID, uuid.UUID{}, false)
}

// SetFollowing makes the caller follow or unfollow the thread of rootID by
// choice, as Mattermost does: an unfollow holds until they reply in it,
// are mentioned in it or follow it again. Following a thread they never
// read starts at its newest reply. Their other devices hear thread.followed
// or thread.unfollowed. rootID must be a thread's first message the caller
// reads; a deleted one can still be unfollowed, not followed.
func (s *Service) SetFollowing(ctx context.Context, rootID uuid.UUID, following bool) error {
	root, a, err := s.k.Message(ctx, rootID)
	if err != nil {
		return err
	}
	if root.Reply() {
		return fmt.Errorf("%w: messageId: a reply; follow the thread's first message", chat.ErrInvalidInput)
	}
	if following && root.Deleted() {
		return fmt.Errorf("%w: the message is deleted", chat.ErrConflict)
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		changed, err := tx.SetThreadFollowing(ctx, rootID, a.Caller.UserID, following)
		if err != nil || !changed {
			return err
		}
		t := chat.ThreadUnfollowed
		if following {
			t = chat.ThreadFollowed
		}
		events.Add(chat.Event{Type: t, Topic: chat.UserTopic(a.Caller.UserID), ChannelID: root.ChannelID, ThreadRootID: rootID})
		return nil
	})
}
