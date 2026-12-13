// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mcpdocs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// acmeTool is a module's tool as it declares it for MCP, on an operation
// the contract has.
func acmeTool() module.MCPTool {
	return module.MCPTool{
		Name: "acme_channels", Description: "The person's channels at Acme.",
		Schema: map[string]any{"type": "object", "properties": map[string]any{}},
		Title:  "List my Acme channels", Operation: "listMyChannels",
		Arguments: func(map[string]any) map[string]any { return nil },
	}
}

// llms.txt lists the operations and the task tools, a module's among
// them.
func TestWriteListsTheTools(t *testing.T) {
	path := filepath.Join(t.TempDir(), "llms.txt")
	if err := WriteLLMsTxt(path, []module.MCPTool{acmeTool()}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(got), "# Aiyori\n") || !strings.Contains(string(got), "`postMessage`") ||
		!strings.Contains(string(got), "- `acme_channels`: The person's channels at Acme. 409 says") {
		t.Errorf("%.200s", got)
	}
}
