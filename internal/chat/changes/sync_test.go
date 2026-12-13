// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package changes_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// synced is two channels ada and bob are in, and ada's cursor after them.
func synced(t *testing.T) (h *chattest.Stack, ada, bob context.Context, adaID, general, plans uuid.UUID, cursor string) {
	t.Helper()
	h = chattest.NewStack(t)
	ada, adaID = h.Member()
	bob, _ = h.Member()
	for _, name := range []string{"general", "plans"} {
		c := h.Channel(ada, name, chat.KindPublic)
		if _, err := h.Channels.Join(bob, c.ID); err != nil {
			t.Fatal(err)
		}
		general, plans = plans, c.ID
	}
	first, err := h.Changes.Sync(ada, "")
	if err != nil || !first.Reset || len(first.Channels) != 2 || len(first.Personal) != 0 {
		t.Fatalf("the first sync: %+v, %v; want a reset with both conversations", first, err)
	}
	return h, ada, bob, adaID, general, plans, first.Cursor
}

func kinds(personal []changes.Personal) []chat.EventType {
	out := make([]chat.EventType, len(personal))
	for i, p := range personal {
		out[i] = p.Kind
	}
	return out
}

func TestSyncReturnsWhatChangedSinceTheCursor(t *testing.T) {
	h, ada, bob, adaID, general, _, cursor := synced(t)
	quiet, err := h.Changes.Sync(ada, cursor)
	if err != nil || quiet.Reset || len(quiet.Channels) != 0 || len(quiet.Personal) != 0 {
		t.Fatalf("nothing happened: %+v, %v", quiet, err)
	}
	m := h.Post(bob, general, "<@"+adaID.String()+"> look")
	got, err := h.Changes.Sync(ada, quiet.Cursor)
	if err != nil || got.Reset || len(got.Channels) != 1 {
		t.Fatalf("after a message: %+v, %v; want the one conversation", got, err)
	}
	// The head says something is unread: a message past what ada read.
	if c := got.Channels[0]; c.ChannelID != general || c.LastMsgSeq != c.Seq || c.LastMsgSeq <= c.ReadSeq {
		t.Errorf("the conversation's head: %+v", c)
	}
	if want := []chat.EventType{chat.MentionAdded}; !slices.Equal(kinds(got.Personal), want) || got.Personal[0].MessageID != m.ID {
		t.Errorf("told ada: %+v, want the mention of the message", got.Personal)
	}
	// Bob is told nothing of ada's mention, and the same cursor repeats.
	if theirs, _ := h.Changes.Sync(bob, quiet.Cursor); len(theirs.Personal) != 0 || len(theirs.Channels) != 1 {
		t.Errorf("bob: %+v, want the conversation and nothing personal", theirs)
	}
	if again, _ := h.Changes.Sync(ada, quiet.Cursor); len(again.Channels) != 1 || len(again.Personal) != 1 {
		t.Errorf("the same cursor again: %+v", again)
	}
	if after, _ := h.Changes.Sync(ada, got.Cursor); len(after.Channels) != 0 || len(after.Personal) != 0 {
		t.Errorf("from the new cursor: %+v, want nothing", after)
	}
}

func TestACursorThatCannotBeContinuedResets(t *testing.T) {
	h, ada, bob, _, general, _, cursor := synced(t)
	one := h.Post(bob, general, "one")
	for name, bad := range map[string]string{"no cursor": "", "another database's": uuid.NewV7().String() + ".1.1", "no cursor at all": "x"} {
		if got, err := h.Changes.Sync(ada, bad); err != nil || !got.Reset || len(got.Channels) != 2 || len(got.Personal) != 0 {
			t.Errorf("%s: %+v, %v; want a reset with every conversation", name, got, err)
		}
	}
	// A cursor older than the changes are kept: what it missed is pruned.
	h.Now = h.Now.Add(changes.Kept)
	if got, _ := h.Changes.Sync(ada, cursor); !got.Reset {
		t.Errorf("a cursor of %s ago: %+v, want a reset", changes.Kept, got)
	}
	// More personal changes than one answer returns.
	fresh, _ := h.Changes.Sync(ada, "")
	for range changes.MaxPersonal + 1 {
		if err := h.Reading.MarkRead(ada, general, one.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := h.Changes.Sync(ada, fresh.Cursor); !got.Reset || len(got.Personal) != 0 {
		t.Errorf("behind %d changes: reset %v with %d changes, want a reset", changes.MaxPersonal+1, got.Reset, len(got.Personal))
	}
}

func TestAKeyLimitedToChannelsSyncsThoseChannels(t *testing.T) {
	h, ada, bob, adaID, general, plans, cursor := synced(t)
	h.Post(bob, general, "<@"+adaID.String()+"> here")
	h.Post(bob, plans, "<@"+adaID.String()+"> and here")
	key := chattest.LimitedKey(ada, plans)
	got, err := h.Changes.Sync(key, cursor)
	if err != nil || len(got.Channels) != 1 || got.Channels[0].ChannelID != plans || len(got.Personal) != 1 || got.Personal[0].ChannelID != plans {
		t.Errorf("a key limited to one channel: %+v, %v", got, err)
	}
	if all, _ := h.Changes.Sync(ada, cursor); len(all.Channels) != 2 || len(all.Personal) != 2 {
		t.Errorf("ada's session: %+v, want both", all)
	}
}

func TestAfterAPruneAReaderFromBeforeItIsReset(t *testing.T) {
	h, ada, bob, _, general, _, _ := synced(t)
	h.Post(bob, general, "one")
	h.Post(bob, general, "two")
	before, _ := h.Changes.Of(ada, general, 0, 0)
	h.Now = h.Now.Add(changes.Kept + time.Second)
	if n, err := h.Changes.Prune(ada); err != nil || n == 0 {
		t.Fatalf("prune: %d, %v", n, err)
	}
	// What a holder of an older position missed is gone: it resets; at
	// the position nothing is missing.
	if got, _ := h.Changes.Of(ada, general, 0, 0); !got.Reset || got.Seq != before.Seq {
		t.Errorf("from the start after the prune: %+v, want a reset to %d", got, before.Seq)
	}
	if got, _ := h.Changes.Of(ada, general, before.Seq, 0); got.Reset || len(got.Items) != 0 {
		t.Errorf("at the position: %+v", got)
	}
}

// A followed thread that got news after the cursor is listed with its
// position, to its followers who are members alone; a reset lists none.
func TestSyncListsTheFollowedThreadsThatMoved(t *testing.T) {
	h, ada, bob, _, general, _, cursor := synced(t)
	root := h.Post(ada, general, "a question")
	before, err := h.Changes.Sync(ada, cursor)
	if err != nil || len(before.Threads) != 0 {
		t.Fatalf("a thread without a reply: %+v, %v", before.Threads, err)
	}
	h.Reply(bob, root, "an answer", false)
	got, err := h.Changes.Sync(ada, before.Cursor)
	if err != nil || len(got.Threads) != 1 || len(got.Channels) != 1 {
		t.Fatalf("after a reply: %+v, %v; want ada's thread and its conversation", got, err)
	}
	// The reply is the conversation's latest change.
	if th, at := got.Threads[0], got.Channels[0].Seq; th.RootID != root.ID || th.ChannelID != general || th.Seq != at {
		t.Errorf("the thread: %+v, want %v at the reply's position %d", th, root.ID, at)
	}
	if after, _ := h.Changes.Sync(ada, got.Cursor); len(after.Threads) != 0 {
		t.Errorf("from the new cursor: %+v", after.Threads)
	}
	if reset, _ := h.Changes.Sync(ada, ""); len(reset.Threads) != 0 {
		t.Errorf("a reset: %+v, want no threads", reset.Threads)
	}
	carol, _ := h.Member()
	if theirs, _ := h.Changes.Sync(carol, before.Cursor); len(theirs.Threads) != 0 {
		t.Errorf("carol, who follows nothing: %+v", theirs.Threads)
	}
}
