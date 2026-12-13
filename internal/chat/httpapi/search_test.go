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

func TestSearchOverHTTP(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true, bob: true})
	c.as = ada
	general := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "general", "kind": "public"}))
	secret := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "secret", "kind": "private"}))
	first := decode[api.Message](t, c.do(http.MethodPost, "/channels/"+general.Id.String()+"/messages", map[string]string{"markdown": "Release notes"}))
	second := decode[api.Message](t, c.do(http.MethodPost, "/channels/"+general.Id.String()+"/messages", map[string]string{"markdown": "release day"}))
	c.do(http.MethodPost, "/channels/"+secret.Id.String()+"/messages", map[string]string{"markdown": "secret release"})

	search := func(query string) api.SearchResults {
		t.Helper()
		rec := c.do(http.MethodGet, "/search/messages?"+query, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("search %s: %d %s", query, rec.Code, rec.Body)
		}
		return decode[api.SearchResults](t, rec)
	}
	c.as = bob
	page := search(url.Values{"q": {"release in:#general"}, "limit": {"1"}}.Encode())
	if len(page.Items) != 1 || page.Items[0].Message.Id != second.Id || page.NextCursor == nil || len(page.Channels) != 1 || page.Channels[0].Role != nil {
		t.Fatalf("first page: %+v", page)
	}
	if s := page.Items[0].Snippet; len(s) != 2 || s[0] != (api.SnippetPart{Text: "release", Match: true}) || s[1].Match {
		t.Errorf("snippet: %+v", s)
	}
	next := search(url.Values{"q": {"release"}, "limit": {"1"}, "cursor": {*page.NextCursor}}.Encode())
	if len(next.Items) != 1 || next.Items[0].Message.Id != first.Id || next.NextCursor != nil {
		t.Errorf("second page, without the private channel: %+v", next)
	}
	ranked := search(url.Values{"q": {"release"}, "sort": {"relevance"}, "limit": {"1"}}.Encode())
	if len(ranked.Items) != 1 || ranked.NextCursor == nil || *ranked.NextCursor == *page.NextCursor {
		t.Errorf("by relevance: %+v", ranked)
	}
	for _, query := range []string{
		"q=has:link",
		"q=release&sort=oldest",
		url.Values{"q": {"release"}, "sort": {"relevance"}, "cursor": {*page.NextCursor}}.Encode(),
	} {
		if rec := c.do(http.MethodGet, "/search/messages?"+query, nil); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", query, rec.Code)
		}
	}
}
