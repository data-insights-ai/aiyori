// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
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

// oneEntry is a source of texts that finds one entry of a record.
type oneEntry struct{ hit search.TextHit }

func (oneEntry) Kind() search.TextKind { return search.TextEntry }
func (oneEntry) Scope() string         { return "" }

func (e oneEntry) FindTexts(context.Context, search.TextQuery) ([]search.TextHit, error) {
	return []search.TextHit{e.hit}, nil
}

// Both searches answer what they find outside messages, without what an
// entry lacks, and leave the field out when they find nothing.
func TestTheSearchesAnswerTextsOverHTTP(t *testing.T) {
	ada := uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true})
	c.as = ada
	general := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "general", "kind": "public"}))
	for _, path := range []string{"/search/messages?q=launch", "/search/workspace?q=launch"} {
		if rec := c.do(http.MethodGet, path, nil); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"texts"`) {
			t.Errorf("%s without texts: %d %s", path, rec.Code, rec.Body)
		}
	}
	hit := search.TextHit{Kind: search.TextEntry, ID: uuid.NewV7(), ChannelID: uuid.UUID(general.Id), EntryKind: "decision", Text: "launch", At: time.Now()}
	c.texts = []search.Texts{oneEntry{hit}}
	for _, path := range []string{"/search/messages?q=launch", "/search/workspace?q=launch"} {
		got := decode[struct {
			Texts []api.SearchText `json:"texts"`
		}](t, c.do(http.MethodGet, path, nil)).Texts
		if len(got) != 1 || uuid.UUID(got[0].Id) != hit.ID || got[0].Kind != "entry" || got[0].EntryKind == nil || *got[0].EntryKind != "decision" ||
			got[0].Title != nil || got[0].MessageId != nil || got[0].Block != nil || len(got[0].Snippet) != 1 || !got[0].Snippet[0].Match {
			t.Errorf("%s: %+v", path, got)
		}
	}
}
