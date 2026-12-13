// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"net/url"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

func TestReactionsAndThreadReadsOverHTTP(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true, bob: true})
	c.as = ada
	general := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "general", "kind": "public"}))
	base := "/channels/" + general.Id.String()
	root := decode[api.Message](t, c.do(http.MethodPost, base+"/messages", map[string]string{"markdown": "root"}))
	c.as = bob
	c.do(http.MethodPost, base+"/join", nil)
	reply := decode[api.Message](t, c.do(http.MethodPost, base+"/messages", map[string]any{"markdown": "reply", "threadRootId": root.Id}))

	emoji := "/messages/" + reply.Id.String() + "/reactions/" + url.PathEscape("👩‍💻")
	if rec := c.do(http.MethodPut, emoji, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("react: %d %s", rec.Code, rec.Body)
	}
	c.as = ada
	replies := decode[api.MessageList](t, c.do(http.MethodGet, "/messages/"+root.Id.String()+"/replies", nil))
	got := replies.Items[0].Reactions
	if len(got) != 1 || got[0].Emoji != "👩‍💻" || got[0].Count != 1 || got[0].Reacted || got[0].UserIds[0].String() != bob.String() {
		t.Errorf("reactions: %+v", got)
	}
	if rec := c.do(http.MethodPut, "/messages/"+reply.Id.String()+"/reactions/ok", nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("text as emoji: %d", rec.Code)
	}

	threads := decode[api.FollowedThreadList](t, c.do(http.MethodGet, "/threads", nil))
	if len(threads.Items) != 1 || threads.Items[0].UnreadCount != 1 || threads.Items[0].LastReplyId != reply.Id || threads.Items[0].Root.Id != root.Id {
		t.Fatalf("threads: %+v", threads.Items)
	}
	if rec := c.do(http.MethodPost, "/messages/"+root.Id.String()+"/read", map[string]any{"messageId": reply.Id}); rec.Code != http.StatusNoContent {
		t.Fatalf("thread read: %d %s", rec.Code, rec.Body)
	}
	threads = decode[api.FollowedThreadList](t, c.do(http.MethodGet, "/threads", nil))
	if threads.Items[0].UnreadCount != 0 {
		t.Errorf("after reading: %+v", threads.Items[0])
	}

	channel := decode[api.Channel](t, c.do(http.MethodGet, base, nil))
	if channel.LastReadId != nil {
		t.Errorf("ada has read %v before reading", channel.LastReadId)
	}
	c.do(http.MethodPost, base+"/read", map[string]any{"messageId": root.Id})
	channel = decode[api.Channel](t, c.do(http.MethodGet, base, nil))
	if channel.LastReadId == nil || *channel.LastReadId != root.Id {
		t.Errorf("read position: %v", channel.LastReadId)
	}
}
