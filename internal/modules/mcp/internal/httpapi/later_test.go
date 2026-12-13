// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"io"
	"net/http"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
)

// withoutSearch is the catalog before CHAT-4 added searchMessages.
func withoutSearch(t *testing.T) []httpapi.Tool {
	t.Helper()
	return slices.DeleteFunc(catalog(t), func(tool httpapi.Tool) bool { return tool.Name == "searchMessages" })
}

func TestATaskToolComesWithItsOperation(t *testing.T) {
	var query string
	api := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/search/messages" {
			query = r.URL.Query().Get("q")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[{"message":{"id":"0199a5a4-0000-7000-8000-000000000010","channelId":"0199a5a4-0000-7000-8000-000000000001",`+
			`"authorId":"0199a5a4-0000-7000-8000-000000000002","authorKind":"person","createdAt":"2026-11-27T10:00:00Z","deleted":false,`+
			`"markdown":"the release is out","replyCount":0,"attachments":[],"reactions":[]},"rank":1,"snippet":[]}],`+
			`"channels":[{"id":"0199a5a4-0000-7000-8000-000000000001","kind":"public","name":"general","topic":"","encrypted":false,`+
			`"createdBy":"0199a5a4-0000-7000-8000-000000000002","createdAt":"2026-11-01T10:00:00Z","archived":false}]}`)
	}
	offered := func(tools []httpapi.Tool) bool {
		for _, tool := range rpc(t, tools, api, nil, "tools/list", map[string]any{})["tools"].([]any) {
			if tool.(map[string]any)["name"] == "search_messages" {
				return true
			}
		}
		return false
	}
	if offered(withoutSearch(t)) || !offered(catalog(t)) {
		t.Fatal("search_messages is not offered exactly when the contract has searchMessages")
	}
	res := rpc(t, catalog(t), api, nil, "tools/call", map[string]any{"name": "search_messages", "arguments": map[string]any{"query": "release in:#general"}})
	got := answer(res)
	results, _ := got["results"].([]any)
	if query != "release in:#general" || len(results) != 1 || results[0].(map[string]any)["conversation"] != "#general" {
		t.Errorf("q %q: %v", query, got)
	}
}
