// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"io"
	"net/http"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
)

// search_workspace calls searchWorkspace as the key's account and links
// each result, so a client cites what it uses.
func TestSearchWorkspaceLinksWhatItFinds(t *testing.T) {
	var query, limit string
	api := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/search/workspace" {
			query, limit = r.URL.Query().Get("q"), r.URL.Query().Get("limit")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[{"message":{"id":"0199a5a4-0000-7000-8000-000000000010","channelId":"0199a5a4-0000-7000-8000-000000000001",`+
			`"authorId":"0199a5a4-0000-7000-8000-000000000002","authorKind":"person","createdAt":"2026-11-27T10:00:00Z","deleted":false,`+
			`"markdown":"we ship on Friday","replyCount":0,"attachments":[],"reactions":[]},"rank":0.03,"snippet":[]}],`+
			`"channels":[{"id":"0199a5a4-0000-7000-8000-000000000001","kind":"public","name":"general","topic":"","encrypted":false,`+
			`"createdBy":"0199a5a4-0000-7000-8000-000000000002","createdAt":"2026-11-01T10:00:00Z","archived":false}],"byMeaning":true}`)
	}
	without := slices.DeleteFunc(catalog(t), func(tool httpapi.Tool) bool { return tool.Name == "searchWorkspace" })
	for _, tool := range rpc(t, without, api, nil, "tools/list", map[string]any{})["tools"].([]any) {
		if tool.(map[string]any)["name"] == "search_workspace" {
			t.Fatal("search_workspace is offered without searchWorkspace")
		}
	}
	call := map[string]any{"name": "search_workspace", "arguments": map[string]any{"query": "when is the release"}}
	got := answer(rpc(t, catalog(t), api, nil, "tools/call", call))
	results, _ := got["results"].([]any)
	if query != "when is the release" || limit != "10" || len(results) != 1 || got["by_meaning"] != true {
		t.Fatalf("q %q limit %q: %v", query, limit, got)
	}
	if r := results[0].(map[string]any); r["link"] != "/messages/0199a5a4-0000-7000-8000-000000000010" || r["conversation"] != "#general" {
		t.Errorf("result %v", r)
	}
}
