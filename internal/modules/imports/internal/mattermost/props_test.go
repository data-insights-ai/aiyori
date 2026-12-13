// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mattermost_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/mattermost"
)

func TestAConversationIsReadByItsParticipantsOrMembers(t *testing.T) {
	for _, c := range []struct {
		line string
		want []string
	}{
		{`{"type":"direct_channel","direct_channel":{"participants":[{"username":"a","msg_count":3,"notify_props":{"desktop":"all"}},{"username":"b"}],` +
			`"shown_by":["a"]}}`, []string{"a", "b"}},
		{`{"type":"direct_channel","direct_channel":{"participants":[{"username":"a"},{"username":"a"}]}}`, []string{"a", "a"}},
		{`{"type":"direct_channel","direct_channel":{"members":["a","b","c"]}}`, []string{"a", "b", "c"}},
	} {
		line, want := c.line, c.want
		l, err := mattermost.Decode([]byte(line))
		if err != nil || !slices.Equal(l.DirectChannel.Usernames(), want) {
			t.Errorf("%s: %v %v", line, l.DirectChannel, err)
		}
	}
	if _, err := mattermost.Decode([]byte(`{"type":"direct_channel","direct_channel":{"header":""}}`)); err == nil {
		t.Error("a conversation of nobody was taken")
	}
}

func TestAPostsTextHoldsItsMessageAttachments(t *testing.T) {
	for _, c := range []struct {
		line string
		want string
	}{
		{`{"type":"direct_post","direct_post":{"channel_members":["a","b"],"user":"a","message":"","create_at":1,"props":{"attachments":[{"pretext":"Build",` +
			`"author_name":"CI","title":"main","title_link":"https://x.example/1","text":"passed","fields":[{"title":"Took",` +
			`"value":"3 min"},{"title":"Tests","value":42}],"id":0,"ts":null}]}}}`,
			"Build\nCI\n**[main](<https://x.example/1>)**\npassed\n**Took**: 3 min\n**Tests**: 42"},
		{`{"type":"post","post":{"team":"t","channel":"c","user":"a","message":"See","create_at":1,"props":{"attachments":[{"title":"x",` +
			`"title_link":"javascript:alert(1)"},{"fallback":"only this"}]}}}`, "See\n\n**x**\n\nonly this"},
		{`{"type":"post","post":{"team":"t","channel":"c","user":"a","message":"Plain","create_at":1,"props":{"attachments":"not a list",` +
			`"from_webhook":"true"}}}`, "Plain"},
		{`{"type":"post","post":{"team":"t","channel":"c","user":"a","message":"","create_at":1,"props":{"failed":true}}}`, ""},
	} {
		line, want := c.line, c.want
		l, err := mattermost.Decode([]byte(line))
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		root := l.Post
		var text string
		if root != nil {
			text = root.Text()
		} else {
			text = l.DirectPost.Text()
		}
		if text != want {
			t.Errorf("%s: %q, want %q", line, text, want)
		}
	}
	long := mattermost.Reply{Message: strings.Repeat("x", mattermost.MaxMessage), Props: mattermost.Props{Attachments: []byte(`[{"text":"more"}]`)}}
	if n := len([]rune(long.Text())); n != mattermost.MaxMessage {
		t.Errorf("a long text is %d characters", n)
	}
}
