// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// An MCP client learns who answers and that the tools may change: the
// server's name and release, and tools.listChanged.
func TestTheMCPEndpointAnnouncesItsReleaseAndChangingTools(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	code, out := w.rpc(t, "Bearer "+w.fullKey(t), "initialize", map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"},
	})
	if code != http.StatusOK {
		t.Fatalf("initialize: %d %v", code, out)
	}
	result, _ := out["result"].(map[string]any)
	server, _ := result["serverInfo"].(map[string]any)
	capabilities, _ := result["capabilities"].(map[string]any)
	tools, _ := capabilities["tools"].(map[string]any)
	if server["name"] != "aiyori" || server["version"] == "" || server["version"] == nil || tools["listChanged"] != true {
		t.Errorf("initialize: %v", result)
	}
}

// A newer server may answer a value of an enum the client's release does
// not know (ADR 0033), so no tool's output schema closes an enum: a client
// that checks the structured answer against it does not refuse the new
// value.
func TestNoToolsAnswerClosesAnEnum(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	scopes, err := testScopes()
	if err != nil {
		t.Fatal(err)
	}
	member := slices.DeleteFunc(scopes.Names(), func(s string) bool { return strings.Contains(s, ":admin-") })
	key, err := w.app.parts.Keys.CreateMyAPIKey(w.session(t, w.owner), identity.NewAPIKey{Name: "everything", Scopes: member})
	if err != nil {
		t.Fatal(err)
	}
	code, out := w.rpc(t, "Bearer "+key.Token, "tools/list", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("tools/list: %d %v", code, out)
	}
	for _, item := range out["result"].(map[string]any)["tools"].([]any) {
		tool := item.(map[string]any)
		if path := enumIn(tool["outputSchema"], ""); path != "" {
			t.Errorf("%s answers a closed enum at %s", tool["name"], path)
		}
	}
}

// enumIn is where v, a JSON schema, holds an enum; "" for nowhere.
func enumIn(v any, at string) string {
	switch v := v.(type) {
	case map[string]any:
		if _, ok := v["enum"]; ok {
			return at + "/enum"
		}
		for k, child := range v {
			if p := enumIn(child, at+"/"+k); p != "" {
				return p
			}
		}
	case []any:
		for _, child := range v {
			if p := enumIn(child, at); p != "" {
				return p
			}
		}
	}
	return ""
}
