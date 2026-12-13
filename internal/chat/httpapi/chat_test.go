// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

func TestAConversationOverHTTP(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true, bob: true})
	c.as = ada

	rec := c.do(http.MethodPost, "/channels", map[string]string{"name": "#General", "kind": "public"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	general := decode[api.Channel](t, rec)
	if *general.Name != "general" || *general.Role != api.ChannelRoleOwner || general.DirectMembers != nil {
		t.Errorf("created %+v", general)
	}
	rec = c.do(http.MethodPost, "/channels", map[string]string{"name": "general", "kind": "private"})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "name") {
		t.Errorf("taken name: %d %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodPost, "/channels", map[string]string{"name": "x", "kind": "direct"}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a direct conversation through createChannel: %d", rec.Code)
	}

	conversation(t, c, general.Id.String(), bob)
}

// conversation posts, edits, pages and opens a direct conversation in the
// channel at id, which ada (the current caller) owns.
func conversation(t *testing.T, c *client, id string, bob uuid.UUID) {
	ada := c.as
	base := "/channels/" + id
	posted := decode[api.Message](t, c.do(http.MethodPost, base+"/messages", map[string]string{"markdown": "first draft"}))
	if rec := c.do(http.MethodPatch, "/messages/"+posted.Id.String(), map[string]string{"markdown": "final draft"}); rec.Code != http.StatusOK {
		t.Errorf("edit: %d %s", rec.Code, rec.Body)
	}

	c.as = bob
	if rec := c.do(http.MethodPost, base+"/messages", map[string]string{"markdown": "hi"}); rec.Code != http.StatusForbidden {
		t.Errorf("post before joining: %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, base+"/join", nil); rec.Code != http.StatusOK {
		t.Fatalf("join: %d %s", rec.Code, rec.Body)
	}
	c.do(http.MethodPost, base+"/messages", map[string]string{"markdown": "hi"})
	page := decode[api.MessageList](t, c.do(http.MethodGet, base+"/messages?limit=1", nil))
	if len(page.Items) != 1 || page.Items[0].Markdown != "hi" || page.NextCursor == nil {
		t.Fatalf("first page: %+v", page)
	}
	// Between them, the line that Bob joined.
	older := decode[api.MessageList](t, c.do(http.MethodGet, base+"/messages?limit=2&cursor="+*page.NextCursor, nil))
	if len(older.Items) != 2 || older.Items[0].System == nil || older.Items[0].System.Kind != api.SystemEventKindJoined ||
		older.Items[1].Markdown != "final draft" || older.Items[1].EditedAt == nil || older.NextCursor != nil {
		t.Errorf("older page: %+v", older)
	}
	versions := decode[api.MessageVersionList](t, c.do(http.MethodGet, "/messages/"+posted.Id.String()+"/versions", nil))
	if len(versions.Items) != 2 || versions.Items[0].Markdown != "first draft" {
		t.Errorf("versions: %+v", versions)
	}
	if rec := c.do(http.MethodGet, base+"/messages?cursor=nope", nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("forged cursor: %d", rec.Code)
	}
	pagesAround(t, c, base, posted.Id.String())
	if rec := c.do(http.MethodDelete, "/messages/"+posted.Id.String(), nil); rec.Code != http.StatusForbidden {
		t.Errorf("delete someone else's: %d", rec.Code)
	}

	directAndMembers(t, c, base, ada, bob)
}

func directAndMembers(t *testing.T, c *client, base string, ada, bob uuid.UUID) {
	direct := decode[api.Channel](t, c.do(http.MethodPost, "/direct-channels", map[string][]string{"userIds": {ada.String()}}))
	if direct.Kind != api.ChannelKindDirect || direct.Name != nil || direct.DirectMembers == nil || len(*direct.DirectMembers) != 2 {
		t.Errorf("direct: %+v", direct)
	}
	mine := decode[api.ChannelList](t, c.do(http.MethodGet, "/channels", nil))
	if len(mine.Items) != 2 {
		t.Errorf("bob's channels: %+v", mine.Items)
	}
	members := decode[api.MemberList](t, c.do(http.MethodGet, base+"/members", nil))
	if len(members.Items) != 2 {
		t.Errorf("members: %+v", members.Items)
	}
	if rec := c.do(http.MethodDelete, base+"/members/"+bob.String(), nil); rec.Code != http.StatusNoContent {
		t.Errorf("leave: %d %s", rec.Code, rec.Body)
	}
}

func TestAPrivateChannelAnswers404ToOutsiders(t *testing.T) {
	ada, eve := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true, eve: true})
	c.as = ada
	hr := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "hr", "kind": "private"}))
	c.as = eve
	for _, path := range []string{"", "/messages", "/members"} {
		if rec := c.do(http.MethodGet, "/channels/"+hr.Id.String()+path, nil); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: %d", path, rec.Code)
		}
	}
	if rec := c.do(http.MethodGet, "/channels/"+uuid.NewV7().String(), nil); rec.Code != http.StatusNotFound {
		t.Errorf("missing channel: %d", rec.Code)
	}
}

// pagesAround opens the page around the message at id, ada's "final
// draft" with bob's "hi" after it, and pages on to the newer one.
func pagesAround(t *testing.T, c *client, base, id string) {
	t.Helper()
	page := decode[api.MessageList](t, c.do(http.MethodGet, base+"/messages?limit=1&around="+id, nil))
	if len(page.Items) != 1 || page.Items[0].Markdown != "final draft" || page.PrevCursor == nil || page.NextCursor != nil {
		t.Fatalf("around: %+v", page)
	}
	newer := decode[api.MessageList](t, c.do(http.MethodGet, base+"/messages?limit=1&after="+*page.PrevCursor, nil))
	if len(newer.Items) != 1 || newer.Items[0].System == nil || newer.PrevCursor == nil || newer.NextCursor == nil {
		t.Errorf("after: %+v", newer)
	}
	if rec := c.do(http.MethodGet, base+"/messages?around="+id+"&cursor="+id, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("around and cursor: %d", rec.Code)
	}
}

// A channel's owner turns link previews of new links off through
// updateChannel, as a key or MCP would; the channel then says so.
func TestAChannelsLinkPreviewsOverHTTP(t *testing.T) {
	ada := uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true})
	c.as = ada
	created := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "links", "kind": "public"}))
	if !created.LinkPreviews {
		t.Fatalf("a new channel: %+v", created)
	}
	rec := c.do(http.MethodPatch, "/channels/"+created.Id.String(), map[string]bool{"linkPreviews": false})
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	read := decode[api.Channel](t, c.do(http.MethodGet, "/channels/"+created.Id.String(), nil))
	if read.LinkPreviews {
		t.Errorf("read back %+v", read)
	}
}
