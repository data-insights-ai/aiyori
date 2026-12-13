// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/modules/mcp/internal/httpapi"
)

func catalog(t *testing.T) []httpapi.Tool {
	t.Helper()
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	tools, err := httpapi.Catalog(spec)
	if err != nil {
		t.Fatal(err)
	}
	return tools
}

// Every operation a key authenticates is a tool, under its contract
// name; what needs a browser session or takes no key is not.
func TestTheCatalogIsWhatAKeyMayCall(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	tools := map[string]httpapi.Tool{}
	for _, tool := range catalog(t) {
		tools[tool.Name] = tool
	}
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			name := strings.ToLower(op.OperationID[:1]) + op.OperationID[1:]
			want := op.Extensions["x-api-key"] != false && (op.Security == nil || len(*op.Security) > 0)
			tool, listed := tools[name]
			if listed != want {
				t.Errorf("%s %s (%s): a tool %v, want %v", method, path, name, listed, want)
				continue
			}
			if listed && (tool.Scope != api.Scope(method, op) || !strings.HasPrefix(tool.Description, op.Summary) || !strings.Contains(tool.Description, tool.Scope)) {
				t.Errorf("%s: scope %s, description %q", name, tool.Scope, tool.Description)
			}
		}
	}
}

func TestAToolSchemaStandsAlone(t *testing.T) {
	for _, tool := range catalog(t) {
		if tool.Name != "postMessage" {
			continue
		}
		var schema struct {
			Properties map[string]any `json:"properties"`
			Required   []string       `json:"required"`
			Defs       map[string]any `json:"$defs"`
		}
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			t.Fatal(err)
		}
		if schema.Properties["channelId"] == nil || schema.Defs["NewMessage"] == nil || !strings.Contains(string(tool.InputSchema), `"#/$defs/NewMessage"`) {
			t.Errorf("postMessage: %s", tool.InputSchema)
		}
		if strings.Contains(string(tool.InputSchema), "#/components/") {
			t.Errorf("postMessage refers to the contract: %s", tool.InputSchema)
		}
		return
	}
	t.Fatal("no postMessage")
}
