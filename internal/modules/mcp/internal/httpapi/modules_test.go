// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"encoding/json/v2"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/bds421/rho-kit/core/v2/validate"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// acmeTools are a module's assistant tools as it declares them for MCP:
// one that reads, one that deletes and answers nothing.
var acmeTools = []module.MCPTool{
	{
		Name: "acme_channels", Description: "The person's channels at Acme.",
		Schema: map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{"most": map[string]any{"type": "integer", "description": "At most this many"}},
		},
		Title: "List my Acme channels", Operation: "listMyChannels", Answer: api.ChannelList{},
		Arguments: func(in map[string]any) map[string]any { return map[string]any{"limit": in["most"]} },
	},
	{
		Name: "acme_forget", Description: "Forget a message at Acme.", Writes: true,
		Schema: map[string]any{"type": "object", "required": []string{"id"}, "properties": map[string]any{"id": map[string]any{"type": "string"}}},
		Title:  "Forget a message at Acme", Destructive: true, Operation: "deleteMessage", Done: "forgotten",
		Arguments: func(in map[string]any) map[string]any { return map[string]any{"messageId": in["id"]} },
	},
}

// A module's tool is listed as its module declares it: the assistant
// tool's name, description (with how the operation refuses) and input
// schema, the title and hints, reaching outside, and the output schema of
// what its operation answers.
func TestAModulesToolIsListedAsDeclared(t *testing.T) {
	res := rpc(t, catalog(t), func(http.ResponseWriter, *http.Request) {}, nil, "tools/list", map[string]any{})
	listed := map[string]map[string]any{}
	for _, item := range res["tools"].([]any) {
		tool := item.(map[string]any)
		listed[tool["name"].(string)] = tool
	}
	for _, d := range acmeTools {
		tool := listed[d.Name]
		if tool == nil {
			t.Fatalf("%s is not listed", d.Name)
		}
		if desc, _ := tool["description"].(string); !strings.HasPrefix(desc, d.Description+" 409 says") || tool["title"] != d.Title {
			t.Errorf("%s: %q %q", d.Name, desc, tool["title"])
		}
		hints, _ := tool["annotations"].(map[string]any)
		if hints["readOnlyHint"] != !d.Writes || hints["destructiveHint"] != d.Destructive || hints["openWorldHint"] != true {
			t.Errorf("%s: hints %v", d.Name, hints)
		}
		got, _ := tool["inputSchema"].(map[string]any)
		delete(got, "x-destructive") // rho-kit marks it for clients that read no hints
		if want := roundTrip(t, d.Schema); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: input %v, declared %v", d.Name, got, want)
		}
	}
	schema, err := validate.SchemaFor[api.ChannelList]()
	if err != nil {
		t.Fatal(err)
	}
	if got := listed["acme_channels"]["outputSchema"]; !reflect.DeepEqual(got, roundTrip(t, schema)) {
		t.Errorf("output %v", got)
	}
	done := map[string]any{"done": map[string]any{"type": "string"}}
	if got := listed["acme_forget"]["outputSchema"].(map[string]any)["properties"]; !reflect.DeepEqual(got, done) {
		t.Errorf("an operation that answers nothing: %v", got)
	}
}

// A call is the declared operation with the arguments the module makes
// of the input; the answer is the operation's, or what the module says
// is done.
func TestAModulesToolCallsItsOperation(t *testing.T) {
	var called []string
	api := func(w http.ResponseWriter, r *http.Request) {
		called = append(called, r.Method+" "+r.URL.String())
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"items":[{"id":"0199a2b0-0000-7000-8000-000000000001","name":"general"}]}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
	got := answer(rpc(t, catalog(t), api, nil, "tools/call", map[string]any{"name": "acme_channels", "arguments": map[string]any{"most": 5}}))
	items, _ := got["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["name"] != "general" {
		t.Errorf("the answer %v", got)
	}
	got = answer(rpc(t, catalog(t), api, nil, "tools/call", map[string]any{"name": "acme_forget", "arguments": map[string]any{"id": "m1"}}))
	if got["done"] != "forgotten" {
		t.Errorf("the answer %v", got)
	}
	if want := []string{"GET /api/v1/channels?limit=5", "DELETE /api/v1/messages/m1"}; !reflect.DeepEqual(called, want) {
		t.Errorf("called %v, want %v", called, want)
	}
}

// roundTrip is v as a client decodes it.
func roundTrip(t *testing.T, v any) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(must(json.Marshal(v)), &out); err != nil {
		t.Fatal(err)
	}
	return out
}
