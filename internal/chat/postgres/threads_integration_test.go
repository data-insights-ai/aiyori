// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/outbox"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/history"
	"github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Threads and read positions against the real schema, as the app login.
func TestThreadsAndUnreadAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob, carol := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true, carol: true}, membackend.New(),
		chat.WithClock(func() time.Time { now = now.Add(time.Second); return now }))
	rooms := channels.New(service, store)
	posts := messages.New(service, store)
	lists := history.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asBob := identity.WithPrincipal(context.Background(), identity.Principal{UserID: bob, Role: identity.RoleMember})

	c, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.Join(asBob, c.ID); err != nil {
		t.Fatal(err)
	}
	root, err := posts.Post(asAda, c.ID, chat.NewMessage{Markdown: "root"})
	if err != nil {
		t.Fatal(err)
	}
	for _, also := range []bool{false, true} {
		if _, err := posts.Post(asBob, c.ID, chat.NewMessage{Markdown: "reply", ThreadRootID: root.ID, AlsoInChannel: also}); err != nil {
			t.Fatal(err)
		}
	}

	page, err := lists.Messages(asAda, c.ID, uuid.UUID{}, 0)
	if items := talk(page.Items); err != nil || len(items) != 2 || items[1].Thread.Replies != 2 || !items[1].Thread.LastReplyAt.Equal(now) {
		t.Errorf("channel: %+v, %v", page.Items, err)
	}
	pagesAround(t, lists, asAda, c.ID, root.ID)
	replies, err := lists.Replies(asAda, root.ID, uuid.UUID{}, 0)
	if err != nil || len(replies.Items) != 2 || replies.Items[0].Markdown != "reply" || !replies.Items[0].AlsoInChannel {
		t.Errorf("replies: %+v, %v", replies.Items, err)
	}

	mine, err := rooms.MyChannels(asAda, uuid.UUID{}, 0, nil)
	if err != nil || !mine.Items[0].Unread {
		t.Errorf("unread before reading: %+v, %v", mine.Items, err)
	}
	if err := reading.New(service, store).MarkRead(asAda, c.ID, page.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := reading.New(service, store).MarkRead(asAda, c.ID, root.ID); err != nil {
		t.Fatal(err)
	}
	if mine, _ := rooms.MyChannels(asAda, uuid.UUID{}, 0, nil); mine.Items[0].Unread {
		t.Errorf("unread after reading, and an older position: %v", mine.Items[0].Unread)
	}

	// The newest message is a reply only in its thread.
	if _, err := posts.Post(asBob, c.ID, chat.NewMessage{Markdown: "late", ThreadRootID: root.ID}); err != nil {
		t.Fatal(err)
	}
	newMemberAgainstPostgreSQL(t, pool, rooms, c.ID, carol, page.Items[0].ID)
}

// newMemberAgainstPostgreSQL joins carol to the channel: her read position
// is the newest message the channel shows, and nothing is unread.
func newMemberAgainstPostgreSQL(t *testing.T, pool *pgxbackend.Pool, service *channels.Service, channel, carol, newestShown uuid.UUID) {
	t.Helper()
	asCarol := identity.WithPrincipal(context.Background(), identity.Principal{UserID: carol, Role: identity.RoleMember})
	if _, err := service.Join(asCarol, channel); err != nil {
		t.Fatal(err)
	}
	var position uuid.UUID
	const read = "SELECT last_read_id FROM chat.members WHERE channel_id = $1 AND user_id = $2"
	err := pool.Pool().QueryRow(context.Background(), read, channel, carol).Scan(&position)
	if err != nil || position != newestShown {
		t.Errorf("a new member's read position %v, want %v: %v", position, newestShown, err)
	}
	if mine, err := service.MyChannels(asCarol, uuid.UUID{}, 0, nil); err != nil || mine.Items[0].Unread {
		t.Errorf("a new member's unread: %+v, %v", mine.Items, err)
	}
}

// Someone removed from a private channel is no longer in its threads'
// participants, so a later reply notifies only the members.
func TestThreadParticipantsAreMembersAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New())
	rooms := channels.New(service, store)
	posts := messages.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asBob := identity.WithPrincipal(context.Background(), identity.Principal{UserID: bob, Role: identity.RoleMember})
	c, err := rooms.CreateChannel(asAda, channels.NewChannel{Name: "design", Kind: chat.KindPrivate})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rooms.AddMember(asAda, c.ID, bob); err != nil {
		t.Fatal(err)
	}
	root, err := posts.Post(asAda, c.ID, chat.NewMessage{Markdown: "root"})
	if err == nil {
		_, err = posts.Post(asBob, c.ID, chat.NewMessage{Markdown: "reply", ThreadRootID: root.ID})
	}
	if err == nil {
		err = rooms.RemoveMember(asAda, c.ID, bob)
	}
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.ThreadParticipants(t.Context(), root.ID)
	if err != nil || len(got) != 1 || got[0] != ada {
		t.Errorf("participants = %v, %v; want ada alone", got, err)
	}
}

// pagesAround reads the channel and the thread of root, which has a
// reply also sent to the channel and one that stays in the thread, around
// and after a message.
func pagesAround(t *testing.T, service *history.Service, as context.Context, channelID, rootID uuid.UUID) {
	t.Helper()
	around, err := service.MessagesAround(as, channelID, rootID, 0)
	if items := talk(around.Items); err != nil || len(items) != 2 || items[1].ID != rootID || around.Prev != (uuid.UUID{}) {
		t.Errorf("around: %+v, %v", around.Items, err)
	}
	if after, err := service.MessagesAfter(as, channelID, rootID, 0); err != nil || len(after.Items) != 1 || !after.Items[0].AlsoInChannel {
		t.Errorf("after: %+v, %v", after.Items, err)
	}
	all, err := service.RepliesAfter(as, rootID, uuid.UUID{}, 0)
	if err != nil || len(all.Items) != 2 {
		t.Fatalf("replies from the oldest: %+v, %v", all.Items, err)
	}
	first, err := service.RepliesAround(as, rootID, all.Items[1].ID, 1)
	if err != nil || len(first.Items) != 1 || first.Prev != all.Items[1].ID {
		t.Errorf("around the first reply: %+v, prev %v, %v", first.Items, first.Prev, err)
	}
}

// An unfollow holds against others' replies and drops out of the list and
// the participants; following again brings the thread back, and the
// unread filter keeps only threads with unread replies.
func TestFollowingAndUnfollowingAgainstPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New())
	rooms, posts, reads := channels.New(service, store), messages.New(service, store), reading.New(service, store)
	asAda := identity.WithPrincipal(context.Background(), identity.Principal{UserID: ada, Role: identity.RoleMember})
	asBob := identity.WithPrincipal(context.Background(), identity.Principal{UserID: bob, Role: identity.RoleMember})
	c := must(rooms.CreateChannel(asAda, channels.NewChannel{Name: "design", Kind: chat.KindPrivate}))(t)
	must(rooms.AddMember(asAda, c.ID, bob))(t)
	root := must(posts.Post(asAda, c.ID, chat.NewMessage{Markdown: "root"}))(t)
	must(posts.Post(asBob, c.ID, chat.NewMessage{Markdown: "reply", ThreadRootID: root.ID}))(t)
	if err := reads.SetFollowing(asAda, root.ID, false); err != nil {
		t.Fatal(err)
	}
	must(posts.Post(asBob, c.ID, chat.NewMessage{Markdown: "again", ThreadRootID: root.ID}))(t)
	if got := must(reads.MyThreads(asAda, uuid.UUID{}, 0, false))(t); len(got.Items) != 0 {
		t.Errorf("threads after unfollowing: %+v", got.Items)
	}
	if got := must(store.ThreadParticipants(t.Context(), root.ID))(t); len(got) != 1 || got[0] != bob {
		t.Errorf("participants = %v, want bob alone", got)
	}
	if m := must(service.Message(asAda, root.ID))(t); m.Following {
		t.Error("the root shows ada following")
	}
	if err := reads.SetFollowing(asAda, root.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := must(reads.MyThreads(asAda, uuid.UUID{}, 0, true))(t); len(got.Items) != 1 || got.Items[0].Unread != 2 || !got.Items[0].Root.Following {
		t.Errorf("unread threads after following again: %+v", got.Items)
	}
	if got := must(reads.MyThreads(asBob, uuid.UUID{}, 0, true))(t); len(got.Items) != 0 {
		t.Errorf("bob's unread threads: %+v, want none", got.Items)
	}
}

// A thread's newest reply, which orders the threads a person follows, is
// kept by triggers: a newer reply moves it, an older one arriving late (an
// import) does not, and removing replies, in one statement across threads
// too, moves it back to the newest left, or to none.
func TestTheNewestReplyOrdersFollowedThreadsInPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	ctx := t.Context()
	ada, bob := uuid.NewV7(), uuid.NewV7()
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	service := chat.NewService(store, chattest.Accounts{ada: true, bob: true}, membackend.New(),
		chat.WithClock(func() time.Time { now = now.Add(time.Second); return now }))
	rooms := channels.New(service, store)
	posts := messages.New(service, store)
	asAda := identity.WithPrincipal(ctx, identity.Principal{UserID: ada, Role: identity.RoleMember})
	asBob := identity.WithPrincipal(ctx, identity.Principal{UserID: bob, Role: identity.RoleMember})
	c := must(rooms.CreateChannel(asAda, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	must(rooms.Join(asBob, c.ID))(t)
	older := must(posts.Post(asAda, c.ID, chat.NewMessage{Markdown: "older"}))(t)
	newer := must(posts.Post(asAda, c.ID, chat.NewMessage{Markdown: "newer"}))(t)
	first := must(posts.Post(asBob, c.ID, chat.NewMessage{Markdown: "first", ThreadRootID: older.ID}))(t)
	second := must(posts.Post(asBob, c.ID, chat.NewMessage{Markdown: "second", ThreadRootID: newer.ID}))(t)
	last := must(posts.Post(asBob, c.ID, chat.NewMessage{Markdown: "last", ThreadRootID: older.ID}))(t)

	threads := func() []reading.FollowedThread {
		t.Helper()
		return must(store.ThreadsOfUser(ctx, reading.ThreadsQuery{UserID: ada, PublicReads: true, UnreadOnly: true, Before: uuid.Max(), Limit: 10}))(t)
	}
	kept := func(root uuid.UUID) *uuid.UUID { t.Helper(); return keptReply(t, pool, root) }
	if got := threads(); len(got) != 2 || got[0].Root.ID != older.ID || got[0].LastReplyID != last.ID ||
		!got[0].LastReplyAt.Equal(last.CreatedAt) || got[0].Unread != 2 {
		t.Fatalf("followed threads: %+v", got)
	}

	// An imported reply older than every other one: its id sorts first.
	late := first.ID
	late[0] = 0
	err := store.InsertMessage(ctx, chat.Message{ID: late, ChannelID: c.ID, AuthorID: bob, CreatedAt: now, ThreadRootID: older.ID, Imported: true})
	if err != nil {
		t.Fatal(err)
	}
	if id := kept(older.ID); id == nil || *id != last.ID {
		t.Errorf("after an older reply: %v, want %v", id, last.ID)
	}

	// One statement removes a reply of each thread: older's newest and
	// newer's only one.
	if _, err := store.DeleteThreads(ctx, []uuid.UUID{last.ID, second.ID}, now); err != nil {
		t.Fatal(err)
	}
	if id := kept(newer.ID); id != nil {
		t.Errorf("a thread without replies keeps %v", id)
	}
	if got := threads(); len(got) != 1 || got[0].Root.ID != older.ID || got[0].LastReplyID != first.ID || got[0].Unread != 2 {
		t.Errorf("after removing replies of both threads: %+v", got)
	}
}

// keptReply is the newest reply the first message root keeps, nil for none.
func keptReply(t *testing.T, pool *pgxbackend.Pool, root uuid.UUID) *uuid.UUID {
	t.Helper()
	var id *uuid.UUID
	if err := pool.Pool().QueryRow(t.Context(), "SELECT last_reply_id FROM chat.messages WHERE id = $1", root).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
