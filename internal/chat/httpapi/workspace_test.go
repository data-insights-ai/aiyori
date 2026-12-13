// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

// wordsOnly is the workspace search with the search turned off, as the
// assistants module answers it then.
type wordsOnly struct{ service *search.Service }

func (w wordsOnly) SearchWorkspace(ctx context.Context, q string, limit int) (search.WorkspacePage, error) {
	page, err := w.service.SearchWorkspace(ctx, search.WorkspaceQuery{Q: q, Limit: limit})
	return search.WorkspacePage{SearchPage: page, Problem: "off"}, err
}

func TestSearchWorkspaceOverHTTP(t *testing.T) {
	ada, bob := uuid.NewV7(), uuid.NewV7()
	c := newClient(t, chattest.Accounts{ada: true, bob: true})
	c.as = ada
	general := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "general", "kind": "public"}))
	secret := decode[api.Channel](t, c.do(http.MethodPost, "/channels", map[string]string{"name": "secret", "kind": "private"}))
	notes := decode[api.Message](t, c.do(http.MethodPost, "/channels/"+general.Id.String()+"/messages", map[string]string{"markdown": "Release notes"}))
	c.do(http.MethodPost, "/channels/"+secret.Id.String()+"/messages", map[string]string{"markdown": "secret release"})

	c.as = bob
	rec := c.do(http.MethodGet, "/search/workspace?q=when+is+the+release&limit=5", nil)
	page := decode[api.WorkspaceSearchResults](t, rec)
	if rec.Code != http.StatusOK || len(page.Items) != 1 || page.Items[0].Message.Id != notes.Id ||
		page.ByMeaning || page.Problem == nil || *page.Problem != "off" {
		t.Errorf("%d %+v", rec.Code, page)
	}
}
