// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// The tools that act on one message, and the listing and status ones,
// each against the services.
func TestTheMessageToolsAct(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	key := w.fullKey(t)
	sent := w.tool(t, key, "send_message", map[string]any{"to": "#allowed", "text": "first"})
	id, _ := sent["id"].(string)
	for _, step := range []struct {
		tool string
		args map[string]any
	}{
		{"react", map[string]any{"message": id, "emoji": "👍"}},
		{"pin_message", map[string]any{"message": id}},
		{"save_message", map[string]any{"message": id}},
		{"edit_message", map[string]any{"message": id, "text": "first, edited"}},
		{"set_status", map[string]any{"emoji": "🌴", "text": "away", "until": "2027-01-01T00:00:00Z"}},
	} {
		if got := w.tool(t, key, step.tool, step.args); got["done"] == nil {
			t.Fatalf("%s: %v", step.tool, got)
		}
	}
	read := w.tool(t, key, "read_conversation", map[string]any{"conversation": "#allowed"})
	msg := read["messages"].([]any)[0].(map[string]any)
	if msg["text"] != "first, edited" || msg["edited"] != true || msg["reactions"] != "👍 1" {
		t.Errorf("after the actions: %v", msg)
	}
	for _, step := range []string{"pin_message", "save_message"} {
		if got := w.tool(t, key, step, map[string]any{"message": id, "undo": true}); got["done"] == nil {
			t.Errorf("%s undo: %v", step, got)
		}
	}
	if got := w.tool(t, key, "react", map[string]any{"message": id, "emoji": "👍", "remove": true}); got["done"] == nil {
		t.Errorf("react remove: %v", got)
	}
	if got := w.tool(t, key, "delete_message", map[string]any{"message": id}); got["done"] == nil {
		t.Errorf("delete: %v", got)
	}
	if got := w.tool(t, key, "set_status", map[string]any{"clear": true}); got["done"] == nil {
		t.Errorf("clear the status: %v", got)
	}
	channels := w.tool(t, key, "list_my_channels", map[string]any{"limit": 2})
	if list, _ := channels["channels"].([]any); len(list) != 2 || channels["next_cursor"] == nil {
		t.Errorf("list_my_channels, two a page: %v", channels)
	}
}

// read_conversation pages older messages with a cursor and shows the
// messages around one.
func TestAConversationReadsInPagesAndAroundAMessage(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	owner := w.session(t, w.owner)
	var ids []string
	for i := range 7 {
		m, err := w.app.chatParts.Messages.Post(owner, w.allowed, chat.NewMessage{Markdown: "message " + string(rune('a'+i))})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID.String())
	}
	key := w.fullKey(t)
	first := w.tool(t, key, "read_conversation", map[string]any{"conversation": "#allowed", "limit": 3})
	cursor, _ := first["older_cursor"].(string)
	if cursor == "" || !strings.Contains(first["note"].(string), "older") {
		t.Fatalf("first page: %v", first)
	}
	older := w.tool(t, key, "read_conversation", map[string]any{"conversation": "#allowed", "limit": 3, "cursor": cursor})
	if msgs := older["messages"].([]any); msgs[2].(map[string]any)["id"] != ids[3] {
		t.Errorf("older page: %v", older)
	}
	around := w.tool(t, key, "read_conversation", map[string]any{"around": ids[3], "limit": 3})
	msgs, _ := around["messages"].([]any)
	if len(msgs) != 3 || msgs[1].(map[string]any)["id"] != ids[3] || around["conversation"] != "#allowed" {
		t.Errorf("around: %v", around)
	}
}

// search_messages is the real searchMessages: it finds by words and
// filters, names the conversation, and a key limited to channels finds
// only in its own.
func TestSearchMessagesFindsWhatTheKeyMayRead(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	owner := w.session(t, w.owner)
	for _, c := range []struct {
		channel string
		text    string
	}{{"allowed", "the release notes are ready"}, {"other", "release party on Friday"}} {
		id := w.allowed
		if c.channel == "other" {
			id = w.other
		}
		if _, err := w.app.chatParts.Messages.Post(owner, id, chat.NewMessage{Markdown: c.text}); err != nil {
			t.Fatal(err)
		}
	}
	found := func(token, query string) []string {
		t.Helper()
		got := w.tool(t, token, "search_messages", map[string]any{"query": query})
		if got["error"] != nil {
			t.Fatalf("%s: %v", query, got)
		}
		var where []string
		for _, r := range got["results"].([]any) {
			res := r.(map[string]any)
			where = append(where, res["conversation"].(string)+": "+res["message"].(map[string]any)["text"].(string))
		}
		slices.Sort(where)
		return where
	}
	key := w.fullKey(t)
	if got := found(key, "release"); len(got) != 2 || !strings.HasPrefix(got[0], "#allowed: ") || !strings.HasPrefix(got[1], "#other: ") {
		t.Errorf("release: %v", got)
	}
	if got := found(key, "release in:#other"); len(got) != 1 || got[0] != "#other: release party on Friday" {
		t.Errorf("release in:#other: %v", got)
	}
	if got := found(w.token, "release"); len(got) != 1 || !strings.HasPrefix(got[0], "#allowed: ") {
		t.Errorf("the limited key: %v", got)
	}
}

// A group is found to be mentioned, and is no conversation to send to.
func TestAGroupIsMentionedNotMessaged(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	key := w.fullKey(t)
	created := w.tool(t, key, "call_api", map[string]any{"operation": "createGroup",
		"arguments": map[string]any{"body": map[string]any{"handle": "backend", "displayName": "Backend team", "memberIds": []any{w.bob.String()}}}})
	if created["status"] != 201.0 {
		t.Fatalf("createGroup: %v", created)
	}
	id := created["body"].(map[string]any)["id"].(string)
	found := w.tool(t, key, "find_person", map[string]any{"query": "back"})
	list, _ := found["people"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["mention"] != "<@group:"+id+">" || list[0].(map[string]any)["handle"] != "@backend" {
		t.Errorf("find_person back: %v", found)
	}
	sent := w.tool(t, key, "send_message", map[string]any{"to": "@backend", "text": "hi"})
	if msg := fmt.Sprint(sent["error"]); !strings.Contains(msg, "is a group") || !strings.Contains(msg, "<@group:"+id+">") {
		t.Errorf("send_message to @backend: %v", sent)
	}
}
