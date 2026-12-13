// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// An unfollow sticks against others' replies, as in Mattermost; replying
// or being mentioned follows again, and so does following by choice.
func TestAnUnfollowHoldsUntilTheyReplyOrAreMentioned(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the replies below need it
	root := h.Post(ada, c.ID, "Release on Friday?")
	h.Reply(bob, root, "Yes", false)
	if !h.following(ada, root.ID) {
		t.Fatal("the first message's author does not follow")
	}

	h.Store.Events()
	if err := h.service.SetFollowing(ada, root.ID, false); err != nil {
		t.Fatal(err)
	}
	if ev := h.Store.Events(); len(ev) != 1 || ev[0].Type != chat.ThreadUnfollowed || ev[0].Topic != chat.UserTopic(adaID) || ev[0].ThreadRootID != root.ID {
		t.Errorf("events = %+v, want thread.unfollowed on ada's topic", ev)
	}
	if err := h.service.SetFollowing(ada, root.ID, false); err != nil || len(h.Store.Events()) != 0 {
		t.Errorf("unfollowing again: %v, want no change", err)
	}
	h.Reply(bob, root, "Or Monday", false)
	if h.following(ada, root.ID) || len(h.threads(ada)) != 0 {
		t.Error("someone else's reply followed ada again")
	}
	if slices.Contains(h.participants(root.ID), adaID) {
		t.Error("a reply still notifies the one who unfollowed")
	}

	h.Reply(bob, root, "Ada? "+chattest.Mention(adaID), false)
	if !h.following(ada, root.ID) {
		t.Error("a mention did not follow ada again")
	}
	if err := h.service.SetFollowing(ada, root.ID, false); err != nil {
		t.Fatal(err)
	}
	h.Reply(ada, root, "Friday", false)
	if !h.following(ada, root.ID) {
		t.Error("her own reply did not follow ada again")
	}
}

// Following by choice starts at the newest reply and notifies of replies.
func TestFollowingAThreadByChoice(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	carol, carolID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID)   //nolint:errcheck // the replies below need it
	h.Channels.Join(carol, c.ID) //nolint:errcheck // a member is notified
	root := h.Post(ada, c.ID, "Plan")
	h.Reply(bob, root, "A", false)
	if h.following(carol, root.ID) {
		t.Fatal("a reader follows")
	}
	h.Store.Events()
	if err := h.service.SetFollowing(carol, root.ID, true); err != nil {
		t.Fatal(err)
	}
	if ev := h.Store.Events(); len(ev) != 1 || ev[0].Type != chat.ThreadFollowed {
		t.Errorf("events = %+v, want thread.followed", ev)
	}
	if got := h.threads(carol); len(got) != 1 || got[0].Unread != 0 || !got[0].Root.Following {
		t.Errorf("carol's threads: %+v, want the thread with nothing unread", got)
	}
	h.Reply(bob, root, "B", false)
	if !slices.Contains(h.participants(root.ID), carolID) {
		t.Error("a follower by choice is not notified of replies")
	}

	reply := h.Reply(bob, root, "C", false)
	if err := h.service.SetFollowing(carol, reply.ID, true); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("following a reply: %v, want invalid input", err)
	}
	if err := h.service.SetFollowing(carol, uuid.NewV7(), true); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("following no message: %v, want not found", err)
	}
}

// The author of a first message follows it before any reply, and an
// unfollow then holds against the first reply.
func TestTheAuthorFollowsAThreadWithoutRepliesAndMayUnfollowIt(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the reply below needs it
	root := h.Post(ada, c.ID, "Plan")
	if !h.following(ada, root.ID) || h.following(bob, root.ID) {
		t.Fatal("following before replies: want the author only")
	}
	if err := h.service.SetFollowing(ada, root.ID, false); err != nil {
		t.Fatal(err)
	}
	h.Reply(bob, root, "Yes", false)
	if h.following(ada, root.ID) {
		t.Error("the first reply followed the author who had unfollowed")
	}
}

func TestTheThreadsListFiltersByUnread(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, _ := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	h.Channels.Join(bob, c.ID) //nolint:errcheck // the replies below need it
	read := h.Post(ada, c.ID, "read")
	unread := h.Post(ada, c.ID, "unread")
	h.Reply(ada, read, "mine", false)
	h.Reply(bob, unread, "news", false)
	page, err := h.service.MyThreads(ada, uuid.UUID{}, 0, true)
	if err != nil || len(page.Items) != 1 || page.Items[0].Root.ID != unread.ID {
		t.Errorf("unread threads: %+v, %v", page.Items, err)
	}
}

// following reads whether the caller follows the thread of rootID, as
// getMessage shows it.
func (h *harness) following(ctx context.Context, rootID uuid.UUID) bool {
	h.T.Helper()
	m, err := h.Service.Message(ctx, rootID)
	if err != nil {
		h.T.Fatal(err)
	}
	return m.Following
}

func (h *harness) participants(rootID uuid.UUID) []uuid.UUID {
	h.T.Helper()
	got, err := h.Store.ThreadParticipants(context.Background(), rootID)
	if err != nil {
		h.T.Fatal(err)
	}
	return got
}
