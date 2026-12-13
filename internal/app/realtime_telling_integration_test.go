// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"context"
	"encoding/json/v2"
	"slices"
	"strconv"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/changes"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/realtime"
)

// told is an event as a browser receives it on its own topic.
type told struct {
	Type         string `json:"type"`
	ChannelID    string `json:"channelId"`
	ThreadRootID string `json:"threadRootId"`
	Seq          int64  `json:"seq"`
	LastMsgSeq   int64  `json:"lastMsgSeq"`
}

// A person who has no conversation open hears on their own topic, which
// the server subscribed, how their conversations stand and of news in a
// thread they follow; once removed, nothing of the conversation. Through
// PostgreSQL's outbox, the relay's publisher, the node and a WebSocket.
func TestAPersonHearsOfConversationsTheyDoNotLookAt(t *testing.T) {
	s := newChatWorld(t)
	rt, address := liveRealtime(t, s)
	bobP, _ := identity.PrincipalFrom(s.bob)
	own := chat.UserTopic(bobP.UserID)
	part := changes.New(s.chats, testdb.ChatStore(s.pool))
	relay := func() {
		t.Helper()
		relayRealtime(t, s.pool, realtime.Publisher{Node: realtime.KitNode{Node: rt.Node}, Members: part.Members, Followers: part.Followers})
	}
	general := must(s.rooms.CreateChannel(s.ada, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	must(s.rooms.Join(s.bob, general.ID))(t)
	root := must(s.posts.Post(s.bob, general.ID, chat.NewMessage{Markdown: "bob's thread"}))(t)
	relay() // what happened before bob connected

	// Bob connects and subscribes to nothing.
	c := dialRealtime(t, address)
	current, _ := token(t, rt.Tokens, bobP)
	if f := c.call("connect", map[string]any{"token": current}); f.Error != nil || f.Connect == nil || len(f.Connect.Subs) != 1 {
		t.Fatalf("connect: %+v %+v, want his own topic from the server", f.Error, f.Connect)
	}
	next := func(kind string) told { return c.told(own, kind) }

	// A message in a conversation he does not look at.
	must(s.posts.Post(s.ada, general.ID, chat.NewMessage{Markdown: "hello"}))(t)
	relay()
	if e := next("channel.advanced"); e.ChannelID != general.ID.String() || e.Seq == 0 || e.LastMsgSeq != e.Seq {
		t.Errorf("after a message: %+v, want the conversation with its positions", e)
	}
	// A reply in the thread he started, which stays in the thread.
	must(s.posts.Post(s.ada, general.ID, chat.NewMessage{Markdown: "a reply", ThreadRootID: root.ID}))(t)
	relay()
	if e := next("thread.advanced"); e.ChannelID != general.ID.String() || e.ThreadRootID != root.ID.String() {
		t.Errorf("after a reply: %+v, want the thread", e)
	}

	// Removed: he hears that his conversations changed, and then nothing
	// of what is written there.
	must(0, s.rooms.RemoveMember(s.ada, general.ID, bobP.UserID))(t)
	relay()
	c.pushes = nil
	for _, after := range []chat.NewMessage{{Markdown: "after bob left"}, {Markdown: "and in his thread", ThreadRootID: root.ID}} {
		must(s.posts.Post(s.ada, general.ID, after))(t)
	}
	relay()
	published(t, rt, c, own) // the next thing on his topic is this
	if slices.ContainsFunc(c.pushes, func(p rtPush) bool { return p.Channel == own }) {
		t.Errorf("after his removal bob heard %+v", c.pushes)
	}
}

// told waits for an event of a kind on the client's own topic.
func (c *rtClient) told(own, kind string) told {
	c.t.Helper()
	for {
		var e told
		if err := json.Unmarshal(c.push(own).Pub.Data, &e); err != nil {
			c.t.Fatal(err)
		}
		if e.Type == kind {
			return e
		}
	}
}

// A connection subscribes to at most realtime.MaxOwnSubscriptions topics
// itself; one more is refused and the connection stays, with the topic
// the server subscribed it to.
func TestAConnectionsOwnSubscriptionsAreBounded(t *testing.T) {
	s := newChatWorld(t)
	rt, address := liveRealtime(t, s)
	bobP, _ := identity.PrincipalFrom(s.bob)
	c := dialRealtime(t, address)
	current, _ := token(t, rt.Tokens, bobP)
	if f := c.call("connect", map[string]any{"token": current}); f.Error != nil {
		t.Fatalf("connect: %+v", f.Error)
	}
	for i := range realtime.MaxOwnSubscriptions + 1 {
		room := must(s.rooms.CreateChannel(s.ada, channels.NewChannel{Name: "room-" + strconv.Itoa(i), Kind: chat.KindPublic}))(t)
		err := c.call("subscribe", map[string]any{"channel": chat.ChannelTopic(room.ID)}).Error
		if past := i >= realtime.MaxOwnSubscriptions; (err != nil) != past {
			t.Fatalf("subscription %d: %+v, want refused only past %d", i+1, err, realtime.MaxOwnSubscriptions)
		}
	}
	published(t, rt, c, chat.UserTopic(bobP.UserID))
}

// A member of a large conversation hears how it stands on its head topic,
// which the server subscribed the connection to, and not on their own;
// once removed, nothing. Over a real connection.
func TestAMemberOfALargeConversationHearsItsHead(t *testing.T) {
	s := newChatWorld(t)
	rt, address := liveRealtime(t, s)
	part := changes.New(s.chats, testdb.ChatStore(s.pool))
	rt.Heads = part.HeadTopics
	relay := func() {
		t.Helper()
		relayRealtime(t, s.pool, realtime.Publisher{
			Node: realtime.KitNode{Node: rt.Node}, Members: part.Members, Followers: part.Followers, Coalesced: rt.PublishHead,
		})
	}
	bobP, _ := identity.PrincipalFrom(s.bob)
	hall := must(s.rooms.CreateChannel(s.ada, channels.NewChannel{Name: "all-hands", Kind: chat.KindPublic}))(t)
	must(s.rooms.Join(s.bob, hall.ID))(t)
	// Large for an hour, as with five hundred members.
	_, err := s.pool.Pool().Exec(t.Context(), `UPDATE chat.channel_heads SET large = true, large_since = now() - interval '1 hour' WHERE channel_id = $1`, hall.ID)
	if err != nil {
		t.Fatal(err)
	}
	relay()

	c := dialRealtime(t, address)
	current, _ := token(t, rt.Tokens, bobP)
	own, head := chat.UserTopic(bobP.UserID), chat.HeadTopic(hall.ID)
	f := c.call("connect", map[string]any{"token": current})
	if f.Error != nil || f.Connect == nil || len(f.Connect.Subs) != 2 || !f.Connect.Subs[head].Recoverable {
		t.Fatalf("connect: %+v %+v, want his own topic and the conversation's head", f.Error, f.Connect)
	}
	if err := c.call("subscribe", map[string]any{"channel": head}).Error; err == nil {
		t.Error("a client subscribed to a head topic itself")
	}
	must(s.posts.Post(s.ada, hall.ID, chat.NewMessage{Markdown: "to everyone"}))(t)
	relay()
	if e := c.told(head, "channel.advanced"); e.ChannelID != hall.ID.String() || e.LastMsgSeq != e.Seq {
		t.Errorf("on the head: %+v", e)
	}
	published(t, rt, c, own)
	if slices.ContainsFunc(c.pushes, func(p rtPush) bool { return p.Channel == own }) {
		t.Errorf("a large conversation was told on his own topic too: %+v", c.pushes)
	}

	must(0, s.rooms.RemoveMember(s.ada, hall.ID, bobP.UserID))(t)
	relay()
	if code := c.unsubscribed(head); code == 0 {
		t.Error("the head topic was not ended")
	}
	must(s.posts.Post(s.ada, hall.ID, chat.NewMessage{Markdown: "after bob left"}))(t)
	relay()
	published(t, rt, c, own)
	if slices.ContainsFunc(c.pushes, func(p rtPush) bool { return p.Channel == head && p.Pub != nil }) {
		t.Errorf("after his removal bob heard of the conversation: %+v", c.pushes)
	}
}

// A conversation that became large while a connection was open: the next
// token refresh subscribes the connection to its head, and one that
// became small again loses it.
func TestATokenRefreshFollowsTheLargeConversations(t *testing.T) {
	s := newChatWorld(t)
	rt, address := liveRealtime(t, s)
	rt.Heads = changes.New(s.chats, testdb.ChatStore(s.pool)).HeadTopics
	bobP, _ := identity.PrincipalFrom(s.bob)
	hall := must(s.rooms.CreateChannel(s.ada, channels.NewChannel{Name: "all-hands", Kind: chat.KindPublic}))(t)
	must(s.rooms.Join(s.bob, hall.ID))(t)
	head := chat.HeadTopic(hall.ID)
	c := dialRealtime(t, address)
	current, _ := token(t, rt.Tokens, bobP)
	if f := c.call("connect", map[string]any{"token": current}); f.Error != nil || len(f.Connect.Subs) != 1 {
		t.Fatalf("connect: %+v %+v, want his own topic alone", f.Error, f.Connect)
	}
	refresh := func(large bool) {
		t.Helper()
		if _, err := s.pool.Pool().Exec(t.Context(), `UPDATE chat.channel_heads SET large = $2 WHERE channel_id = $1`, hall.ID, large); err != nil {
			t.Fatal(err)
		}
		current, _ := token(t, rt.Tokens, bobP)
		if f := c.call("refresh", map[string]any{"token": current}); f.Error != nil {
			t.Fatalf("refresh: %+v", f.Error)
		}
	}
	refresh(true)
	published(t, rt, c, head) // he hears the head now
	refresh(false)
	if code := c.unsubscribed(head); code == 0 {
		t.Error("the head topic of a conversation that is small again was kept")
	}
}

// A person added to a large conversation while connected: the replica
// that holds the connection subscribes it to the conversation's head, and
// they hear how it stands without connecting anew; one who was removed
// again before that does not.
func TestAnOpenConnectionFollowsALargeConversationItsPersonJoins(t *testing.T) {
	s := newChatWorld(t)
	rt, address := liveRealtime(t, s)
	part := changes.New(s.chats, testdb.ChatStore(s.pool))
	rt.Heads = part.HeadTopics
	relay := func() {
		t.Helper()
		relayRealtime(t, s.pool, realtime.Publisher{
			Node: realtime.KitNode{Node: rt.Node}, Members: part.Members, Coalesced: rt.PublishHead, FollowHead: rt.FollowHead,
		})
	}
	bobP, _ := identity.PrincipalFrom(s.bob)
	hall := must(s.rooms.CreateChannel(s.ada, channels.NewChannel{Name: "all-hands", Kind: chat.KindPublic}))(t)
	head := chat.HeadTopic(hall.ID)
	// A hundred members nobody is told of: the next one makes it large.
	_, err := s.pool.Pool().Exec(t.Context(), `INSERT INTO chat.members (channel_id, user_id, role, joined_at)
		SELECT $1, gen_random_uuid(), 'member', now() FROM generate_series(1, $2)`, hall.ID, chat.LargeFrom)
	if err != nil {
		t.Fatal(err)
	}
	relay()
	c := dialRealtime(t, address)
	current, _ := token(t, rt.Tokens, bobP)
	if f := c.call("connect", map[string]any{"token": current}); f.Error != nil || len(f.Connect.Subs) != 1 {
		t.Fatalf("connect: %+v %+v, want his own topic alone", f.Error, f.Connect)
	}

	must(s.rooms.AddMember(s.ada, hall.ID, bobP.UserID))(t)
	relay()
	must(s.posts.Post(s.ada, hall.ID, chat.NewMessage{Markdown: "welcome"}))(t)
	relay()
	if e := c.told(head, "channel.advanced"); e.ChannelID != hall.ID.String() {
		t.Errorf("on the head he joined: %+v", e)
	}

	// Removed before the replicas were told he joined: the telling
	// subscribes him and finds him gone.
	must(0, s.rooms.RemoveMember(s.ada, hall.ID, bobP.UserID))(t)
	relay()
	c.unsubscribed(head)
	if err := rt.FollowHead(bobP.UserID, hall.ID); err != nil {
		t.Fatal(err)
	}
	c.unsubscribed(head) // subscribed, then ended on the same replica
	must(s.posts.Post(s.ada, hall.ID, chat.NewMessage{Markdown: "after bob left"}))(t)
	relay()
	published(t, rt, c, chat.UserTopic(bobP.UserID))
	if slices.ContainsFunc(c.pushes, func(p rtPush) bool { return p.Channel == head && p.Pub != nil }) {
		t.Errorf("after his removal bob heard of the conversation: %+v", c.pushes)
	}
}

// A large public conversation made private: a non-member's connection
// that held its head topic loses it, as everyone loses the conversation's
// own topic; a member's keeps it and goes on hearing how it stands.
func TestAConversationMadePrivateEndsTheHeadOfNonMembers(t *testing.T) {
	s := newChatWorld(t)
	rt, address := liveRealtime(t, s)
	part := changes.New(s.chats, testdb.ChatStore(s.pool))
	relay := func() {
		t.Helper()
		relayRealtime(t, s.pool, realtime.Publisher{
			Node: realtime.KitNode{Node: rt.Node}, Members: part.Members, Coalesced: rt.PublishHead, PrivateHead: rt.PrivateHead,
		})
	}
	adaP, _ := identity.PrincipalFrom(s.ada)
	bobP, _ := identity.PrincipalFrom(s.bob)
	hall := must(s.rooms.CreateChannel(s.ada, channels.NewChannel{Name: "all-hands", Kind: chat.KindPublic}))(t)
	// A change gives the conversation its head, which is then marked large.
	must(s.posts.Post(s.ada, hall.ID, chat.NewMessage{Markdown: "hello"}))(t)
	_, err := s.pool.Pool().Exec(t.Context(), `UPDATE chat.channel_heads SET large = true, large_since = now() - interval '1 hour' WHERE channel_id = $1`, hall.ID)
	if err != nil {
		t.Fatal(err)
	}
	relay()
	head := chat.HeadTopic(hall.ID)
	// Bob reads the public channel but is no member. His connection is
	// given its head all the same, as when his removal's unsubscribe was
	// lost: chat names it among his heads, so no trim takes it either.
	rt.Heads = func(ctx context.Context, user uuid.UUID, reach []uuid.UUID) ([]uuid.UUID, error) {
		ids, err := part.HeadTopics(ctx, user, reach)
		if user == bobP.UserID {
			ids = append(ids, hall.ID)
		}
		return ids, err
	}

	adas := dialRealtime(t, address)
	adaToken, _ := token(t, rt.Tokens, adaP)
	if f := adas.call("connect", map[string]any{"token": adaToken}); f.Error != nil || f.Connect == nil {
		t.Fatalf("ada connects: %+v", f.Error)
	} else if _, ok := f.Connect.Subs[head]; !ok {
		t.Fatalf("ada, a member, connected without the head: %+v", f.Connect.Subs)
	}
	bobs := dialRealtime(t, address)
	bobToken, _ := token(t, rt.Tokens, bobP)
	if f := bobs.call("connect", map[string]any{"token": bobToken}); f.Error != nil || f.Connect == nil {
		t.Fatalf("bob connects: %+v", f.Error)
	} else if _, ok := f.Connect.Subs[head]; !ok {
		t.Fatalf("bob's connection was not given the head: %+v", f.Connect.Subs)
	}

	private := chat.KindPrivate
	must(s.rooms.UpdateChannel(s.ada, hall.ID, channels.ChannelChange{Kind: &private}))(t)
	relay()
	bobs.unsubscribed(head)

	must(s.posts.Post(s.ada, hall.ID, chat.NewMessage{Markdown: "only for members now"}))(t)
	relay()
	if e := adas.told(head, "channel.advanced"); e.ChannelID != hall.ID.String() {
		t.Errorf("ada heard on the head %+v", e)
	}
	if slices.ContainsFunc(adas.pushes, func(p rtPush) bool { return p.Channel == head && p.Unsubscribe != nil }) {
		t.Errorf("ada, a member, lost the head: %+v", adas.pushes)
	}
}
