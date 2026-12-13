// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"io"
	"net/http"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
)

// search_handbook calls searchHandbook as the key's account and hands
// back each section with its link.
func TestSearchHandbookLinksTheSections(t *testing.T) {
	var query, limit string
	api := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/handbook/search" {
			query, limit = r.URL.Query().Get("q"), r.URL.Query().Get("limit")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[{"page":"Assistants","section":"Translate a message",`+
			`"link":"/docs/how-to/use/assistants#translate-a-message","text":"Choose **Translate**."}]}`)
	}
	without := slices.DeleteFunc(catalog(t), func(tool httpapi.Tool) bool { return tool.Name == "searchHandbook" })
	for _, tool := range rpc(t, without, api, nil, "tools/list", map[string]any{})["tools"].([]any) {
		if tool.(map[string]any)["name"] == "search_handbook" {
			t.Fatal("search_handbook is offered without searchHandbook")
		}
	}
	got := answer(rpc(t, catalog(t), api, nil, "tools/call", map[string]any{"name": "search_handbook", "arguments": map[string]any{"query": "translate"}}))
	sections, _ := got["sections"].([]any)
	if query != "translate" || limit != "3" || len(sections) != 1 {
		t.Fatalf("q %q limit %q: %v", query, limit, got)
	}
	if s := sections[0].(map[string]any); s["link"] != "/docs/how-to/use/assistants#translate-a-message" || s["section"] != "Translate a message" {
		t.Errorf("section %v", s)
	}
}
