// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/app/features/featurestest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// llms.txt lists the modules' MCP tools, which only the module list
// knows: the mcp module's role llms-txt writes it with them (make
// generate), as committed.
func TestLLMsTxtIsCurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "llms.txt")
	if err := moduleCommand(t, "llms-txt").Run(t.Context(), &module.Env{}, module.CommandCore{MCPTools: module.MCPToolsOf(features.List())},
		[]string{path}); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile("../../web/public/llms.txt")
	if err != nil {
		t.Fatal(err)
	}
	if string(written) != string(committed) {
		t.Error("web/public/llms.txt is out of date: run make generate")
	}
}

func moduleCommand(t *testing.T, name string) module.Command {
	t.Helper()
	for _, m := range features.List() {
		if i := slices.IndexFunc(m.Commands, func(c module.Command) bool { return c.Name == name }); i >= 0 {
			return m.Commands[i]
		}
	}
	t.Fatalf("no module has the role %s", name)
	return module.Command{}
}

// The MCP endpoint offers every module's declared tool to a key that may
// call its operation, with its title.
func TestTheMCPEndpointOffersTheModulesTools(t *testing.T) {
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
	titles := map[string]any{}
	for _, tool := range out["result"].(map[string]any)["tools"].([]any) {
		titles[tool.(map[string]any)["name"].(string)] = tool.(map[string]any)["title"]
	}
	declared := module.MCPToolsOf(featurestest.List())
	if len(declared) == 0 {
		t.Fatal("no module declares an MCP tool")
	}
	for _, d := range declared {
		if titles[d.Name] != d.Title {
			t.Errorf("%s: listed as %v, declared %q", d.Name, titles[d.Name], d.Title)
		}
	}
}

// The roles that write generated files print no service log into a
// build's output; the service's roles do.
func TestTheGeneratingRolesAreQuiet(t *testing.T) {
	for role, want := range map[string]bool{"llms-txt": true, "mcp-docs": true, "serve": false, "extract-text": false} {
		if quiet(role) != want {
			t.Errorf("%s: quiet %v", role, !want)
		}
	}
}
