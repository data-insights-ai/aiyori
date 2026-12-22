// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// changesCases are what a changes.Store holds of the changes a browser
// syncs (ADR 0032).
var changesCases = cases{
	{"events and notifications are written only inside a transaction", eventsInTx},
	{"a conversation's changes are listed after a position", conversationChanges},
	{"members who leave together each take a position, in turn", leavingTogether},
	{"heads, followed threads and personal changes are listed since a sync point", syncedSince},
	{"old changes are pruned, but a conversation's head", prunedChanges},
	{"members by id and the conversations whose head a person follows", headTopics},
}

// emit writes the events in one transaction.
func emit(t *testing.T, s Store, events ...chat.Event) {
	t.Helper()
	err := s.InTx(t.Context(), func(ctx context.Context, tx chat.Store) error { return tx.Emit(ctx, events...) })
	if err != nil {
		t.Fatal(err)
	}
}

// posted is the event of a message shown in its channel.
func posted(m chat.Message) chat.Event {
	return chat.Event{
		Type: chat.MessagePosted, Topic: chat.ChannelTopic(m.ChannelID), ChannelID: m.ChannelID, MessageID: m.ID, ThreadRootID: m.ThreadRootID,
		News: m.ThreadRootID == (uuid.UUID{}), ThreadNews: m.ThreadRootID != (uuid.UUID{}),
	}
}

func eventsInTx(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	m := post(t, s, c.ID, ada, uuid.UUID{}, 2)
	if err := s.Emit(ctx, posted(m)); err == nil {
		t.Error("an event emitted outside a transaction")
	}
	if err := s.Notify(ctx, notify.Seen{UserID: ada, ChannelID: c.ID}); err == nil {
		t.Error("a notification written outside a transaction")
	}
	err := s.InTx(ctx, func(ctx context.Context, tx chat.Store) error {
		if err := tx.Emit(ctx, posted(m)); err != nil {
			return err
		}
		return tx.Notify(ctx, notify.Seen{UserID: ada, ChannelID: c.ID})
	})
	if err != nil {
		t.Errorf("inside: %v", err)
	}
}

func leavingTogether(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c, other := channel(t, s, chat.KindPublic, "general", ada, 1), channel(t, s, chat.KindPublic, "other", ada, 1)
	first, second := c.ID, other.ID
	if first.Compare(second) > 0 {
		first, second = second, first
	}
	left := func(channelID uuid.UUID) chat.Event {
		e := chat.ChannelEvent(chat.MemberRemoved, channelID)
		e.UserID, e.Meta = uuid.NewV7(), true
		return e
	}
	person := uuid.NewV7()
	emit(t, s, chat.ChannelEvent(chat.GroupLinksChanged, first), left(first), left(first), left(first), left(second),
		chat.Event{Type: chat.ChannelsChanged, Topic: chat.UserTopic(person), ChannelID: first},
		chat.Event{Type: chat.ChannelsChanged, Topic: chat.UserTopic(uuid.NewV7()), ChannelID: first})
	emit(t, s, left(first))
	got := must(s.ChangesSince(ctx, first, 0, 10))(t)
	want := []chat.EventType{chat.GroupLinksChanged, chat.MemberRemoved, chat.MemberRemoved, chat.MemberRemoved, chat.MemberRemoved}
	if len(got.Items) != len(want) {
		t.Fatalf("changes %+v, want %v", got.Items, want)
	}
	for i, item := range got.Items {
		if item.Seq != int64(i+1) || item.Kind != want[i] {
			t.Errorf("change %d: %+v, want %s at %d", i, item, want[i], i+1)
		}
	}
	if got := must(s.ChangesSince(ctx, second, 0, 10))(t); len(got.Items) != 1 || got.Items[0].Seq != 1 {
		t.Errorf("the other conversation's changes %+v, want one", got.Items)
	}
}

func conversationChanges(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c, quiet := channel(t, s, chat.KindPublic, "general", ada, 1), channel(t, s, chat.KindPublic, "quiet", ada, 1)
	first, second := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 3)
	emit(t, s, posted(first))
	emit(t, s, posted(second), chat.Event{Type: chat.MessageEdited, Topic: chat.ChannelTopic(c.ID), ChannelID: c.ID, MessageID: first.ID})
	all := must(s.ChangesSince(ctx, c.ID, 0, 10))(t)
	if len(all.Items) != 3 || all.Reset || all.Seq != all.Items[2].Seq || all.Items[0].MessageID != first.ID || all.Items[2].Kind != chat.MessageEdited {
		t.Fatalf("every change: %+v", all)
	}
	if after := must(s.ChangesSince(ctx, c.ID, all.Items[0].Seq, 10))(t); len(after.Items) != 2 || after.Items[0].MessageID != second.ID {
		t.Errorf("after the first: %+v", after)
	}
	if now := must(s.ChangesSince(ctx, c.ID, all.Seq, 10))(t); len(now.Items) != 0 || now.Reset || now.Seq != all.Seq {
		t.Errorf("after the last: %+v", now)
	}
	if none := must(s.ChangesSince(ctx, quiet.ID, 0, 10))(t); len(none.Items) != 0 || none.Reset || none.Seq != 0 {
		t.Errorf("a conversation that never changed: %+v", none)
	}
}

func syncedSince(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	c, other := channel(t, s, chat.KindPublic, "general", ada, 1), channel(t, s, chat.KindPublic, "other", ada, 1)
	join(t, s, c.ID, bob, chat.RoleMember, 1)
	join(t, s, other.ID, bob, chat.RoleMember, 1)
	root := post(t, s, c.ID, ada, uuid.UUID{}, 2)
	emit(t, s, posted(root))
	if err := s.FollowThread(ctx, root.ID, bob, uuid.UUID{}, false); err != nil {
		t.Fatal(err)
	}
	point := must(s.SyncPoint(ctx))(t)
	reply := post(t, s, c.ID, ada, root.ID, 3)
	emit(t, s, posted(reply), chat.Event{Type: chat.ChannelsChanged, Topic: chat.UserTopic(bob), ChannelID: other.ID})
	// What commits after a point is read; what committed before it may be
	// read again, as an older transaction still running holds the point
	// back. So the lists hold these changes, and may hold more.
	heads := must(s.HeadsSince(ctx, bob, point.Xmin, nil))(t)
	if !slices.ContainsFunc(heads, func(h chat.Head) bool { return h.ChannelID == c.ID && h.Seq != 0 }) {
		t.Errorf("heads since the point miss the reply's conversation: %+v", heads)
	}
	within := must(s.HeadsSince(ctx, bob, point.Xmin, []uuid.UUID{other.ID}))(t)
	if slices.ContainsFunc(within, func(h chat.Head) bool { return h.ChannelID != other.ID }) {
		t.Errorf("heads outside the reach: %+v", within)
	}
	threads := must(s.ThreadsSince(ctx, bob, point.Xmin, nil))(t)
	if !slices.ContainsFunc(threads, func(h chat.ThreadHead) bool { return h.RootID == root.ID && h.ChannelID == c.ID }) {
		t.Errorf("followed threads since the point miss the reply's: %+v", threads)
	}
	personal := must(s.PersonalSince(ctx, bob, point.Xmin, 10))(t)
	told := func(p changes.Personal) bool { return p.Kind == chat.ChannelsChanged && p.ChannelID == other.ID }
	if !slices.ContainsFunc(personal, told) {
		t.Errorf("bob's personal changes since the point miss the one after it: %+v", personal)
	}
	// A point is the oldest transaction still running, which any other
	// session may hold back: a later point is no earlier and may read again
	// what the first read, but misses nothing committed after it.
	later := must(s.SyncPoint(ctx))(t)
	if later.Epoch != point.Epoch || later.Xmin < point.Xmin {
		t.Errorf("a later point %+v is before %+v", later, point)
	}
	news := post(t, s, other.ID, ada, uuid.UUID{}, 4)
	emit(t, s, posted(news), chat.Event{Type: chat.ChannelsChanged, Topic: chat.UserTopic(bob), ChannelID: c.ID})
	heads = must(s.HeadsSince(ctx, bob, later.Xmin, nil))(t)
	if !slices.ContainsFunc(heads, func(h chat.Head) bool { return h.ChannelID == other.ID }) {
		t.Errorf("heads since a later point miss the news after it: %+v", heads)
	}
	personal = must(s.PersonalSince(ctx, bob, later.Xmin, 10))(t)
	if !slices.ContainsFunc(personal, func(p changes.Personal) bool { return p.ChannelID == c.ID }) {
		t.Errorf("personal changes since a later point miss the one after it: %+v", personal)
	}
}

func prunedChanges(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	first, second := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 3)
	emit(t, s, posted(first))
	emit(t, s, posted(second), chat.Event{Type: chat.ChannelsChanged, Topic: chat.UserTopic(ada), ChannelID: c.ID})
	head := must(s.ChangesSince(ctx, c.ID, 0, 10))(t).Seq
	if n := must(s.PruneChanges(ctx, time.Now().Add(-time.Hour)))(t); n != 0 {
		t.Errorf("pruned changes from before an hour ago: %d", n)
	}
	if n := must(s.PruneChanges(ctx, time.Now().Add(time.Hour)))(t); n < 3 {
		t.Errorf("pruned: %d, want the two of the conversation and the personal one", n)
	}
	if got := must(s.ChangesSince(ctx, c.ID, 0, 10))(t); !got.Reset || got.Seq != head {
		t.Errorf("after pruning, the head stays: %+v", got)
	}
}

func headTopics(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	small, large := channel(t, s, chat.KindPublic, "small", ada, 1), channel(t, s, chat.KindPublic, "large", bob, 1)
	join(t, s, small.ID, bob, chat.RoleMember, 1)
	join(t, s, large.ID, ada, chat.RoleMember, 1)
	for range chat.LargeFrom {
		join(t, s, large.ID, uuid.NewV7(), chat.RoleMember, 1)
	}
	added := chat.Event{Type: chat.MemberAdded, Topic: chat.ChannelTopic(large.ID), ChannelID: large.ID, UserID: ada, Meta: true}
	emit(t, s, added, posted(post(t, s, small.ID, bob, uuid.UUID{}, 2)))
	if got := must(s.MemberIDsOfChannel(ctx, small.ID))(t); !sameSet(got, []uuid.UUID{ada, bob}) {
		t.Errorf("small's members: %v", got)
	}
	if got := must(s.HeadTopicsOf(ctx, ada, nil, 10))(t); !slices.Equal(got, []uuid.UUID{large.ID}) {
		t.Errorf("ada's large conversations: %v", got)
	}
	if got := must(s.HeadTopicsOf(ctx, ada, []uuid.UUID{small.ID}, 10))(t); !slices.Equal(got, []uuid.UUID{small.ID}) {
		t.Errorf("ada's conversations within a reach: %v", got)
	}
}
