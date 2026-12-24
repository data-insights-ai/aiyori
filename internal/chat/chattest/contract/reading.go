// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"reflect"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/reading"
)

// readingCases are what a reading.Store holds of read positions and followed
// threads.
var readingCases = cases{
	{"a read position moves forward, or as set", readPositions},
	{"a thread is followed, unfollowed and followed again", follows},
	{"a thread's read position moves forward, or as set", threadPositions},
	{"reading a thread one does not follow is recorded without following it", unfollowedThreadRead},
	{"followed threads are listed newest reply first", followedThreads},
}

func readPositions(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	join(t, s, c.ID, bob, chat.RoleMember, 1)
	first, second := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 3)
	position := func() uuid.UUID { t.Helper(); return must(s.Member(ctx, c.ID, bob))(t).LastReadID }
	looked := func() bool { t.Helper(); return must(s.Member(ctx, c.ID, bob))(t).Looked }
	if looked() {
		t.Error("a new member has looked already")
	}
	if err := s.MarkRead(ctx, c.ID, bob, second.ID, at(4)); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkRead(ctx, c.ID, bob, first.ID, at(5)); err != nil {
		t.Fatal(err)
	}
	if !looked() {
		t.Error("a member who marked something read has not looked")
	}
	if got := position(); got != second.ID {
		t.Errorf("marking an older one read moved the position back: %v", got)
	}
	if err := s.SetReadPosition(ctx, c.ID, bob, first.ID); err != nil {
		t.Fatal(err)
	}
	if got := position(); got != first.ID {
		t.Errorf("set back: %v", got)
	}
	states, err := s.ReadStates(ctx, c.ID, uuid.UUID{}, second.ID, []uuid.UUID{ada, bob, uuid.NewV7()})
	if err != nil || !reflect.DeepEqual(states, map[uuid.UUID]bool{ada: false, bob: false}) {
		t.Errorf("read states of the second: %v, %v", states, err)
	}
	if states, err := s.ReadStates(ctx, c.ID, uuid.UUID{}, first.ID, []uuid.UUID{bob}); err != nil || !states[bob] {
		t.Errorf("bob read the first: %v, %v", states, err)
	}
	if err := s.SetReadPosition(ctx, c.ID, bob, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	if got := position(); got != (uuid.UUID{}) {
		t.Errorf("set to nothing read: %v", got)
	}
}

func follows(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	join(t, s, c.ID, bob, chat.RoleMember, 1)
	root, other, never := post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 2), post(t, s, c.ID, ada, uuid.UUID{}, 2)
	post(t, s, c.ID, bob, other.ID, 3)
	followed := func() map[uuid.UUID]bool {
		t.Helper()
		return must(s.FollowsAmong(ctx, bob, []uuid.UUID{root.ID, other.ID, never.ID}))(t)
	}
	for _, id := range []uuid.UUID{root.ID, other.ID} {
		if err := s.FollowThread(ctx, id, bob, uuid.UUID{}, false); err != nil {
			t.Fatal(err)
		}
	}
	if changed, err := s.SetThreadFollowing(ctx, other.ID, bob, false); err != nil || !changed {
		t.Errorf("unfollowed: %v, %v", changed, err)
	}
	if changed, err := s.SetThreadFollowing(ctx, other.ID, bob, false); err != nil || changed {
		t.Errorf("unfollowed again: %v, %v", changed, err)
	}
	if got := followed(); !reflect.DeepEqual(got, map[uuid.UUID]bool{root.ID: true, other.ID: false}) {
		t.Errorf("followed and unfollowed: %v", got)
	}
	if who := must(s.ThreadParticipants(ctx, other.ID))(t); !slices.Equal(who, []uuid.UUID{ada}) {
		t.Errorf("participants without who unfollowed: %v", who)
	}
	if err := s.FollowThread(ctx, other.ID, bob, uuid.UUID{}, false); err != nil {
		t.Fatal(err)
	}
	if got := followed(); got[other.ID] {
		t.Errorf("an unfollowed thread is followed again without refollow: %v", got)
	}
	if err := s.FollowMentioned(ctx, other.ID, bob); err != nil {
		t.Fatal(err)
	}
	if got := followed(); !got[other.ID] {
		t.Errorf("a mention follows an unfollowed thread again: %v", got)
	}
	must(s.SetThreadFollowing(ctx, other.ID, bob, false))(t)
	if err := s.FollowThread(ctx, other.ID, bob, uuid.UUID{}, true); err != nil {
		t.Fatal(err)
	}
	if got := followed(); !got[other.ID] {
		t.Errorf("refollowed: %v", got)
	}
}

func threadPositions(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	join(t, s, c.ID, bob, chat.RoleMember, 1)
	root := post(t, s, c.ID, ada, uuid.UUID{}, 2)
	first, second := post(t, s, c.ID, ada, root.ID, 3), post(t, s, c.ID, ada, root.ID, 4)
	readOf := func(id uuid.UUID) bool {
		t.Helper()
		return must(s.ReadStates(ctx, c.ID, root.ID, id, []uuid.UUID{bob}))(t)[bob]
	}
	if err := s.FollowThread(ctx, root.ID, bob, first.ID, false); err != nil {
		t.Fatal(err)
	}
	if !readOf(first.ID) || readOf(second.ID) {
		t.Error("following with a read position: the first is read, the second is not")
	}
	if moved, err := s.MarkThreadRead(ctx, root.ID, bob, second.ID, at(5)); err != nil || !moved {
		t.Errorf("marked read: %v, %v", moved, err)
	}
	if moved, err := s.MarkThreadRead(ctx, root.ID, bob, first.ID, at(6)); err != nil || moved {
		t.Errorf("marked an older one read: %v, %v", moved, err)
	}
	if err := s.SetThreadRead(ctx, root.ID, bob, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	if readOf(first.ID) {
		t.Error("set to nothing read, the first is read")
	}
	if err := s.FollowThread(ctx, root.ID, bob, second.ID, false); err != nil {
		t.Fatal(err)
	}
	if !readOf(second.ID) {
		t.Error("following again with a read position does not move it")
	}
}

func followedThreads(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	public := channel(t, s, chat.KindPublic, "general", ada, 1)
	private := channel(t, s, chat.KindPrivate, "team", ada, 1)
	join(t, s, private.ID, bob, chat.RoleMember, 1)
	older, newer, quiet := post(t, s, public.ID, ada, uuid.UUID{}, 2), post(t, s, private.ID, ada, uuid.UUID{}, 2), post(t, s, public.ID, ada, uuid.UUID{}, 2)
	olderReply := post(t, s, public.ID, ada, older.ID, 3)
	newerReply := post(t, s, private.ID, ada, newer.ID, 4)
	for _, root := range []uuid.UUID{older.ID, newer.ID, quiet.ID} {
		if err := s.FollowThread(ctx, root, bob, uuid.UUID{}, false); err != nil {
			t.Fatal(err)
		}
	}
	must(s.MarkThreadRead(ctx, newer.ID, bob, newerReply.ID, at(5)))(t)
	list := func(q reading.ThreadsQuery) []uuid.UUID {
		t.Helper()
		q.UserID, q.Limit = bob, 10
		if q.Before == (uuid.UUID{}) {
			q.Before = uuid.Max()
		}
		got := must(s.ThreadsOfUser(ctx, q))(t)
		out := make([]uuid.UUID, len(got))
		for i, f := range got {
			out[i] = f.Root.ID
		}
		return out
	}
	for _, c := range []struct {
		q    reading.ThreadsQuery
		want []uuid.UUID
	}{
		{reading.ThreadsQuery{PublicReads: true}, []uuid.UUID{newer.ID, older.ID}},
		{reading.ThreadsQuery{}, []uuid.UUID{newer.ID}},
		{reading.ThreadsQuery{PublicReads: true, UnreadOnly: true}, []uuid.UUID{older.ID}},
		{reading.ThreadsQuery{PublicReads: true, Reach: []uuid.UUID{public.ID}}, []uuid.UUID{older.ID}},
		{reading.ThreadsQuery{PublicReads: true, Roots: []uuid.UUID{older.ID}}, []uuid.UUID{older.ID}},
		{reading.ThreadsQuery{PublicReads: true, Before: newerReply.ID}, []uuid.UUID{older.ID}},
	} {
		if got := list(c.q); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.q, got, c.want)
		}
	}
	got := must(s.ThreadsOfUser(ctx, reading.ThreadsQuery{UserID: bob, PublicReads: true, Before: uuid.Max(), Limit: 10}))(t)
	if f := got[1]; f.LastReplyID != olderReply.ID || !f.LastReplyAt.Equal(at(3)) || f.Unread != 1 || f.Root.ID != older.ID {
		t.Errorf("the older thread: %+v", f)
	}
}

// unfollowedThreadRead: web push asks ReadStates before it sends a reply
// that waited (a conversation at the push level all), so reading a thread
// one does not follow must be recorded too; it neither makes them follow
// nor stops a thread's author from hearing of new replies.
func unfollowedThreadRead(t *testing.T, s Store) {
	ctx, ada, bob := t.Context(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "general", ada, 1)
	join(t, s, c.ID, bob, chat.RoleMember, 1)
	root := post(t, s, c.ID, ada, uuid.UUID{}, 2)
	first, second := post(t, s, c.ID, ada, root.ID, 3), post(t, s, c.ID, ada, root.ID, 4)
	moved, err := s.MarkThreadRead(ctx, root.ID, bob, first.ID, at(5))
	if err != nil || !moved {
		t.Fatalf("a reader who does not follow: %v, %v", moved, err)
	}
	read := must(s.ReadStates(ctx, c.ID, root.ID, first.ID, []uuid.UUID{bob}))(t)
	unreadLater := must(s.ReadStates(ctx, c.ID, root.ID, second.ID, []uuid.UUID{bob}))(t)
	if !read[bob] || unreadLater[bob] {
		t.Errorf("read up to the first: %v, the second: %v", read[bob], unreadLater[bob])
	}
	follows := must(s.FollowsAmong(ctx, bob, []uuid.UUID{root.ID}))(t)
	if follows[root.ID] {
		t.Error("reading made the reader follow the thread")
	}
	must(s.MarkThreadRead(ctx, root.ID, ada, second.ID, at(6)))(t)
	participants := must(s.ThreadParticipants(ctx, root.ID))(t)
	if !slices.Contains(participants, ada) || slices.Contains(participants, bob) {
		t.Errorf("after reading, those a reply notifies: %v, want the author and not the reader", participants)
	}
	err = s.FollowThread(ctx, root.ID, bob, uuid.UUID{}, false)
	if err != nil {
		t.Fatal(err)
	}
	follows = must(s.FollowsAmong(ctx, bob, []uuid.UUID{root.ID}))(t)
	if !follows[root.ID] {
		t.Error("following without refollow (an import) after only reading: still not following")
	}
	carl := uuid.NewV7()
	join(t, s, c.ID, carl, chat.RoleMember, 1)
	must(s.MarkThreadRead(ctx, root.ID, carl, second.ID, at(7)))(t)
	changed, err := s.SetThreadFollowing(ctx, root.ID, carl, false)
	if err != nil || !changed {
		t.Fatalf("unfollowing a thread only read: %v, %v, want a change", changed, err)
	}
	err = s.FollowThread(ctx, root.ID, carl, uuid.UUID{}, false)
	if err != nil {
		t.Fatal(err)
	}
	follows = must(s.FollowsAmong(ctx, carl, []uuid.UUID{root.ID}))(t)
	if follows[root.ID] {
		t.Error("an unfollow after reading did not stick")
	}
}
