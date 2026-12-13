// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

func TestDirectoryOverHTTP(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true, bob: true})
	c.as = ada
	for _, n := range []string{"ops", "general", "random"} {
		c.do(http.MethodPost, "/channels", map[string]string{"name": n, "kind": "public"})
	}
	c.do(http.MethodPost, "/channels", map[string]string{"name": "secret", "kind": "private"})

	c.as = bob
	page := decode[api.ChannelList](t, c.do(http.MethodGet, "/channel-directory?q=O&sort=name&limit=1", nil))
	if len(page.Items) != 1 || *page.Items[0].Name != "ops" || page.NextCursor == nil {
		t.Fatalf("first page: %+v", page)
	}
	if got := page.Items[0]; got.Role != nil || got.MemberCount == nil || *got.MemberCount != 1 {
		t.Errorf("a channel bob is not in: role %v, members %v", got.Role, got.MemberCount)
	}
	next := decode[api.ChannelList](t, c.do(http.MethodGet, "/channel-directory?q=O&sort=name&limit=1&cursor="+*page.NextCursor, nil))
	if len(next.Items) != 1 || *next.Items[0].Name != "random" || next.NextCursor != nil {
		t.Errorf("second page: %+v", next)
	}
	if got := decode[api.ChannelList](t, c.do(http.MethodGet, "/channel-directory?type=private", nil)); len(got.Items) != 0 {
		t.Errorf("ada's private channel listed to bob: %+v", got.Items)
	}
	c.as = ada
	got := decode[api.ChannelList](t, c.do(http.MethodGet, "/channel-directory?type=private", nil))
	if len(got.Items) != 1 || got.Items[0].Kind != api.ChannelKindPrivate {
		t.Errorf("ada's private channels: %+v", got.Items)
	}
	if rec := c.do(http.MethodGet, "/channel-directory?sort=size", nil); rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
		t.Errorf("an unknown order: %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/channel-directory?type=direct", nil); rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
		t.Errorf("an unknown type: %d", rec.Code)
	}
}
