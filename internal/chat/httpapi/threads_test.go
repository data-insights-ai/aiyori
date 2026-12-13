// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"strconv"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

func TestAThreadAndReadPositionOverHTTP(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true, bob: true})
	c.as = ada
	general := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "general", "kind": "public"}))
	base := "/channels/" + general.Id.String()
	root := decode[api.Message](t, c.do(http.MethodPost, base+"/messages", map[string]string{"markdown": "root"}))

	c.as = bob
	c.do(http.MethodPost, base+"/join", nil)
	rec := c.do(http.MethodPost, base+"/messages", map[string]any{"markdown": "reply", "threadRootId": root.Id, "alsoInChannel": true})
	if rec.Code != http.StatusCreated {
		t.Fatalf("reply: %d %s", rec.Code, rec.Body)
	}
	reply := decode[api.Message](t, rec)
	if reply.ThreadRootId == nil || *reply.ThreadRootId != root.Id || reply.AlsoInChannel == nil || !*reply.AlsoInChannel {
		t.Errorf("reply: %+v", reply)
	}

	replies := decode[api.MessageList](t, c.do(http.MethodGet, "/messages/"+root.Id.String()+"/replies", nil))
	if len(replies.Items) != 1 || replies.Items[0].Id != reply.Id {
		t.Errorf("replies: %+v", replies.Items)
	}
	thread := "/messages/" + root.Id.String() + "/replies"
	around := decode[api.MessageList](t, c.do(http.MethodGet, thread+"?around="+reply.Id.String(), nil))
	if len(around.Items) != 1 || around.Items[0].Id != reply.Id || around.PrevCursor != nil || around.NextCursor != nil {
		t.Errorf("around the reply: %+v", around)
	}
	if rec := c.do(http.MethodGet, thread+"?around="+root.Id.String(), nil); rec.Code != http.StatusNotFound {
		t.Errorf("around the root, no reply: %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, thread+"?after="+reply.Id.String()+"&cursor="+reply.Id.String(), nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("after and cursor: %d", rec.Code)
	}
	got := decode[api.Message](t, c.do(http.MethodGet, "/messages/"+root.Id.String(), nil))
	if got.ReplyCount != 1 || got.LastReplyAt == nil || got.ThreadRootId != nil {
		t.Errorf("root: %+v", got)
	}

	c.as = ada
	if !unreadOf(t, c) {
		t.Error("nothing unread before reading")
	}
	if rec := c.do(http.MethodPost, base+"/read", map[string]any{"messageId": reply.Id}); rec.Code != http.StatusNoContent {
		t.Fatalf("read: %d %s", rec.Code, rec.Body)
	}
	if unreadOf(t, c) {
		t.Error("unread after reading")
	}
}

// unreadOf is whether the caller's one channel has something unread; a
// channel has no count, only a direct conversation does.
func unreadOf(t *testing.T, c *client) bool {
	t.Helper()
	mine := decode[api.ChannelList](t, c.do(http.MethodGet, "/channels", nil))
	if len(mine.Items) != 1 || mine.Items[0].Unread == nil || mine.Items[0].UnreadCount != nil || mine.Items[0].Head == nil {
		t.Fatalf("my channels: %+v", mine.Items)
	}
	return *mine.Items[0].Unread
}

func TestAChannelsChangesOverHTTP(t *testing.T) {
	ada, eve := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true, eve: true})
	c.as = ada
	plans := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "plans", "kind": "private"}))
	base := "/channels/" + plans.Id.String()
	root := decode[api.Message](t, c.do(http.MethodPost, base+"/messages", map[string]string{"markdown": "root"}))
	reply := decode[api.Message](t, c.do(http.MethodPost, base+"/messages", map[string]any{"markdown": "reply", "threadRootId": root.Id}))

	all := decode[api.ChannelChangeEntryList](t, c.do(http.MethodGet, base+"/changes", nil))
	if all.Reset || len(all.Items) < 2 || all.Seq != all.Items[len(all.Items)-1].Seq {
		t.Fatalf("changes: %+v", all)
	}
	last := all.Items[len(all.Items)-1]
	if last.Kind != "message.posted" || last.MessageId == nil || *last.MessageId != reply.Id || last.ThreadRootId == nil || *last.ThreadRootId != root.Id {
		t.Errorf("the last change: %+v, want the reply in its thread", last)
	}
	before := all.Items[len(all.Items)-2]
	if before.Kind != "message.posted" || before.MessageId == nil || *before.MessageId != root.Id || before.ThreadRootId != nil {
		t.Errorf("the change before: %+v, want the first message and no thread", before)
	}
	since := decode[api.ChannelChangeEntryList](t, c.do(http.MethodGet, base+"/changes?since="+strconv.FormatInt(before.Seq, 10)+"&limit=5", nil))
	if len(since.Items) != 1 || since.Items[0].Seq != last.Seq {
		t.Errorf("since the first message: %+v", since)
	}
	past := decode[api.ChannelChangeEntryList](t, c.do(http.MethodGet, base+"/changes?since="+strconv.FormatInt(all.Seq+10, 10), nil))
	if !past.Reset || len(past.Items) != 0 || past.Seq != all.Seq {
		t.Errorf("past the position: %+v, want a reset", past)
	}
	c.as = eve
	if rec := c.do(http.MethodGet, base+"/changes", nil); rec.Code != http.StatusNotFound {
		t.Errorf("an outsider reads the changes: %d", rec.Code)
	}
}

func TestSyncOverHTTP(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true, bob: true})
	c.as = ada
	general := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "general", "kind": "public"}))
	base := "/channels/" + general.Id.String()
	first := decode[api.Sync](t, c.do(http.MethodGet, "/sync", nil))
	if !first.Reset || first.Cursor == "" || len(first.Changes) != 0 {
		t.Fatalf("the first sync: %+v", first)
	}
	c.as = bob
	c.do(http.MethodPost, base+"/join", nil)
	posted := decode[api.Message](t, c.do(http.MethodPost, base+"/messages", map[string]string{"markdown": "<@" + ada.String() + "> look"}))

	c.as = ada
	got := decode[api.Sync](t, c.do(http.MethodGet, "/sync?cursor="+first.Cursor, nil))
	if got.Reset || len(got.Channels) != 1 || got.Channels[0].ChannelId != general.Id || got.Channels[0].LastMsgSeq != got.Channels[0].Seq {
		t.Fatalf("after a message: %+v", got)
	}
	if len(got.Changes) != 1 || got.Changes[0].Kind != "mention.added" || got.Changes[0].MessageId == nil || *got.Changes[0].MessageId != posted.Id {
		t.Errorf("told ada: %+v, want the mention", got.Changes)
	}
	if quiet := decode[api.Sync](t, c.do(http.MethodGet, "/sync?cursor="+got.Cursor, nil)); quiet.Reset || len(quiet.Channels) != 0 || len(quiet.Changes) != 0 {
		t.Errorf("from the new cursor: %+v", quiet)
	}
	if foreign := decode[api.Sync](t, c.do(http.MethodGet, "/sync?cursor=another", nil)); !foreign.Reset {
		t.Errorf("a cursor of another database: %+v, want a reset", foreign)
	}
}

// A client refetches the conversations an event names, not its list: the
// list by id has those the caller is in, as the list shows them.
func TestMyChannelsByIDHasOnlyThoseNamed(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true, bob: true})
	c.as = ada
	general := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "general", "kind": "public"}))
	design := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "design", "kind": "public"}))
	c.do(http.MethodPost, "/channels/"+general.Id.String()+"/messages", map[string]string{"markdown": "hello"})
	c.as = bob
	c.do(http.MethodPost, "/channels/"+general.Id.String()+"/join", nil)
	mine := decode[api.ChannelList](t, c.do(http.MethodGet, "/channels?id="+general.Id.String()+"&id="+design.Id.String(), nil))
	if len(mine.Items) != 1 || mine.Items[0].Id != general.Id || mine.Items[0].Head == nil || mine.NextCursor != nil {
		t.Errorf("bob's by id: %+v", mine)
	}
	many := "/channels?id=" + general.Id.String()
	for range 100 {
		many += "&id=" + uuid.NewV7().String()
	}
	if rec := c.do(http.MethodGet, many, nil); rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
		t.Errorf("101 ids: %d", rec.Code)
	}
}

// A followed thread by its first message carries its position, which sync
// names it at.
func TestMyThreadsByRootHasOnlyThoseNamed(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true, bob: true})
	c.as = ada
	general := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "general", "kind": "public"}))
	base := "/channels/" + general.Id.String()
	asked := decode[api.Message](t, c.do(http.MethodPost, base+"/messages", map[string]string{"markdown": "a question"}))
	other := decode[api.Message](t, c.do(http.MethodPost, base+"/messages", map[string]string{"markdown": "another"}))
	first := decode[api.Sync](t, c.do(http.MethodGet, "/sync", nil))
	c.as = bob
	c.do(http.MethodPost, base+"/join", nil)
	for _, root := range []api.Message{asked, other} {
		c.do(http.MethodPost, base+"/messages", map[string]any{"markdown": "an answer", "threadRootId": root.Id})
	}
	c.as = ada
	synced := decode[api.Sync](t, c.do(http.MethodGet, "/sync?cursor="+first.Cursor, nil))
	if len(synced.Threads) != 2 {
		t.Fatalf("sync: %+v, want both threads", synced.Threads)
	}
	named := decode[api.FollowedThreadList](t, c.do(http.MethodGet, "/threads?root="+asked.Id.String()+"&root="+uuid.NewV7().String(), nil))
	if len(named.Items) != 1 || named.Items[0].Root.Id != asked.Id || named.Items[0].UnreadCount != 1 || named.NextCursor != nil {
		t.Fatalf("ada's by first message: %+v", named)
	}
	for _, th := range synced.Threads {
		if th.ThreadRootId == asked.Id && th.Seq != named.Items[0].Seq {
			t.Errorf("sync's position %d, the list's %d", th.Seq, named.Items[0].Seq)
		}
	}
	many := "/threads?root=" + asked.Id.String()
	for range 100 {
		many += "&root=" + uuid.NewV7().String()
	}
	if rec := c.do(http.MethodGet, many, nil); rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
		t.Errorf("101 roots: %d", rec.Code)
	}
}
