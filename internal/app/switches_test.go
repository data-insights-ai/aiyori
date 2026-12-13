// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/features/featurestest"
	"github.com/data-insights-ai/aiyori/internal/app/switches"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

// testSwitches are kill switches a test flips.
type testSwitches struct {
	mu      sync.Mutex
	off     map[string]bool
	changed chan struct{}
}

func newTestSwitches() *testSwitches {
	return &testSwitches{off: map[string]bool{}, changed: make(chan struct{})}
}

func (s *testSwitches) On(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.off[name]
}

func (s *testSwitches) Changed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}

func (s *testSwitches) set(name string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.off[name] = !on
	close(s.changed)
	s.changed = make(chan struct{})
}

// Every built module's part of the contract names its operations to its
// switch: a new module's operations cannot escape it.
func TestEveryModulesOperationsHaveItsSwitch(t *testing.T) {
	t.Parallel()
	app := newTestApp(t, identitytest.NewStore(), "dev")
	owners, err := switches.Operations(app.features)
	if err != nil {
		t.Fatal(err)
	}
	owns := map[string]bool{}
	for _, owner := range owners {
		owns[owner] = true
	}
	for _, b := range app.features {
		if b.API != nil && !b.AlwaysOn && !owns[b.Name] {
			t.Errorf("module %s has an API but no operation under its switch", b.Name)
		}
	}
}

// A switched-off module's operation answers switched-off with
// Retry-After, over HTTP and through MCP, whose list leaves out its tools;
// once on, it answers again.
func TestASwitchedOffModuleIsRefusedOverHTTPAndMCP(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	key := w.fullKey(t)
	var tool, owner string
	for _, m := range featurestest.List() {
		if len(m.MCPTools) > 0 {
			tool, owner = m.MCPTools[0].Name, m.Name
			break
		}
	}
	listed := func() bool {
		_, out := w.rpc(t, "Bearer "+key, "tools/list", map[string]any{})
		for _, t := range out["result"].(map[string]any)["tools"].([]any) {
			if t.(map[string]any)["name"] == tool {
				return true
			}
		}
		return false
	}
	if !listed() {
		t.Fatalf("%s's tool %s is not listed while it is on", owner, tool)
	}
	w.app.switches.set("emoji", false)
	w.app.switches.set(owner, false)
	rec := w.callWith(t, key, http.MethodGet, "/emoji", "")
	switched := strings.Contains(rec.Body.String(), "#"+api.ProblemSwitchedOff.Name)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" || !switched {
		t.Errorf("over HTTP: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	got := w.tool(t, key, "call_api", map[string]any{"operation": "listCustomEmoji", "arguments": map[string]any{}})
	if got["status"] != 503.0 {
		t.Errorf("through MCP: %v", got)
	}
	described := w.tool(t, key, "describe_api", map[string]any{"operation": "listCustomEmoji"})
	if note, _ := described["note"].(string); !strings.Contains(note, "switched off") {
		t.Errorf("described: %v", described)
	}
	if listed() {
		t.Errorf("%s's tool %s is listed while %s is off", owner, tool, owner)
	}
	w.app.switches.set("emoji", true)
	if rec := w.callWith(t, key, http.MethodGet, "/emoji", ""); rec.Code != http.StatusOK {
		t.Errorf("switched on again: %d %s", rec.Code, rec.Body)
	}
}
