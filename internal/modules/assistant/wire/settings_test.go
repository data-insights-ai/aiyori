// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire

import (
	"maps"
	"net/netip"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/billing"
)

// opened reads the settings of a role, then makes the provider in demo.
func opened(t *testing.T, key bool, demo demoMode) (aiConfig, error) {
	t.Helper()
	var env module.Env
	c := loadAIConfig(&env, key)
	if err := env.Err(); err != nil {
		return c, err
	}
	return c, c.open(demo)
}

// Outside demo mode the configured key has no limit, and only the work
// role holds it.
func TestTheConfiguredKeyIsTheWorkRolesWithoutALimit(t *testing.T) {
	t.Setenv("AI_PROVIDER", "anthropic")
	t.Setenv("AI_ORGANIZATION_KEY", "test-only")
	work, err := opened(t, true, demoMode{})
	if err != nil || work.fallback == nil || work.fallback.MonthlyLimit != nil {
		t.Errorf("the configured key outside demo mode: %+v, %v", work.fallback, err)
	}
	if work.fallback.Secret != "test-only" || announced(nil, work) != nil {
		t.Errorf("the work role announces what it holds: %+v", work.fallback)
	}
	// The api learns the key's provider from the work role's announcement.
	if api, err := opened(t, false, demoMode{}); err != nil || api.fallback != nil || announced(nil, api) == nil {
		t.Errorf("the api holds the configured key: %+v, %v", api.fallback, err)
	}
}

// The scripted model runs in demo mode alone, and there the configured
// key has the demo's limit.
func TestTheScriptedModelAndItsLimitNeedDemoMode(t *testing.T) {
	t.Setenv("AI_PROVIDER", "scripted")
	if _, err := opened(t, false, demoMode{}); err == nil || !strings.Contains(err.Error(), "DEMO_MODE") {
		t.Errorf("the scripted model outside demo mode: %v", err)
	}
	if c, err := opened(t, false, demoMode{on: true, language: "es"}); err != nil || c.fallback == nil || c.fallback.Provider != "scripted" {
		t.Errorf("the scripted model in demo mode: %+v, %v", c.fallback, err)
	}
	t.Setenv("AI_PROVIDER", "anthropic")
	t.Setenv("AI_ORGANIZATION_KEY", "test-only")
	t.Setenv("DEMO_AI_LIMIT", "2.5")
	work, err := opened(t, true, demoMode{on: true, language: "en"})
	if err != nil || work.fallback == nil || work.fallback.MonthlyLimit == nil || *work.fallback.MonthlyLimit != billing.Micros(2_500_000) {
		t.Errorf("the configured key in demo mode %+v, %v", work.fallback, err)
	}
	t.Setenv("DEMO_AI_LIMIT", "-1")
	if _, err := opened(t, true, demoMode{on: true}); err == nil || !strings.Contains(err.Error(), "DEMO_AI_LIMIT") {
		t.Errorf("a negative limit: %v", err)
	}
}

// Each listed server runs sandboxes of its network, and each internet
// server needs a proxy of its own (docs/explanation/agent-tools.md); without one, the proxies go
// unused.
func TestSandboxServersAreListedPerNetwork(t *testing.T) {
	t.Setenv("SANDBOX_URL", "http://10.213.6.10:8080, http://10.213.6.11:8080")
	t.Setenv("SANDBOX_API_KEY_1", "offline-key-1")
	t.Setenv("SANDBOX_API_KEY_2", "offline-key-2")
	t.Setenv("SANDBOX_INTERNET_URL", "http://10.213.6.20:8080")
	t.Setenv("SANDBOX_INTERNET_API_KEY_1", "internet-key-1")
	t.Setenv("SANDBOX_INTERNET_PROXY", "http://10.213.8.2:3128")
	var env module.Env
	c := loadSandboxConfig(&env)
	if err := env.Err(); err != nil || !maps.Equal(c.limits.Servers, map[string]int{"offline": 2, "internet": 1}) {
		t.Fatalf("servers %v, %v", c.limits.Servers, err)
	}
	t.Setenv("SANDBOX_INTERNET_PROXY", "")
	env = module.Env{}
	if c := loadSandboxConfig(&env); env.Err() == nil || c.limits.Servers["internet"] != 0 {
		t.Errorf("internet servers without a proxy: %v, %v", c.limits.Servers, env.Err())
	}
	// Compose names the proxies whether or not the sandbox profile runs.
	t.Setenv("SANDBOX_INTERNET_URL", "")
	t.Setenv("SANDBOX_INTERNET_PROXY", "http://10.213.8.2:3128,http://10.213.10.2:3128")
	env = module.Env{}
	if c := loadSandboxConfig(&env); env.Err() != nil || c.limits.Servers["internet"] != 0 {
		t.Errorf("proxies without an internet server: %v, %v", c.limits.Servers, env.Err())
	}
}

// The docker proxy knows each server by its address and the network of
// its sandboxes; anything else is a mistake that stops it.
func TestDockerClientsAreAddressAndNetwork(t *testing.T) {
	got, err := dockerClients("10.213.11.10=aiyori-sandboxes-1, 10.213.11.11=aiyori-sandboxes-2")
	if err != nil || len(got) != 2 || got[netip.MustParseAddr("10.213.11.11")] != "aiyori-sandboxes-2" {
		t.Errorf("clients %v, %v", got, err)
	}
	for _, bad := range []string{"", "opensandbox-1=aiyori-sandboxes-1", "10.213.11.10"} {
		if _, err := dockerClients(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
