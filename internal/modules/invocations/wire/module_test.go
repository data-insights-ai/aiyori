// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/wire"
)

// The module cannot be switched off, has its schema and declares its
// personal data with a retention; it builds without
// AGENT_INVOCATION_RETENTION on the core's run retention, and not
// without either.
func TestTheModuleIsAlwaysOnWithItsPersonalData(t *testing.T) {
	m := wire.Module()
	p, err := m.Configure(&module.Env{})(moduletest.Core(t))
	if err != nil || !m.AlwaysOn || m.Schema == nil || !p.Personal.Keeps() || p.Personal.Retain == nil {
		t.Fatalf("module %+v provides %+v, %v", m, p, err)
	}
	core := moduletest.Core(t)
	core.RunRetention = 0
	_, err = m.Configure(&module.Env{})(core)
	if err == nil {
		t.Error("built without a retention")
	}
	t.Setenv("AGENT_INVOCATION_RETENTION", "720h")
	env := &module.Env{}
	_, err = m.Configure(env)(core)
	if err != nil || env.Err() != nil {
		t.Errorf("with its own retention: %v, %v", err, env.Err())
	}
}

// A retention that is no duration stops the start.
func TestABadRetentionFails(t *testing.T) {
	t.Setenv("AGENT_INVOCATION_RETENTION", "ten years")
	env := &module.Env{}
	wire.Module().Configure(env)
	if env.Err() == nil {
		t.Error("accepted")
	}
}

// The caps are the module's keyed limiters, sized by their settings; a
// bad one stops the start, and a core whose api registered no such
// limiter refuses the build.
func TestTheCapsAreTheModulesLimiters(t *testing.T) {
	m := wire.Module()
	names := map[string]int{}
	for _, l := range m.Limits {
		names[l.Name] = l.Count
	}
	if names["agent-invocations-per-asker"] != 30 || names["agent-invocations-per-channel"] != 60 {
		t.Errorf("limits %+v", m.Limits)
	}
	t.Setenv("AGENT_INVOCATIONS_PER_ASKER_PER_HOUR", "many")
	env := &module.Env{}
	m.Configure(env)
	if env.Err() == nil {
		t.Error("a bad cap is accepted")
	}
	core := moduletest.Core(t)
	core.Limiter = func(string) module.Limiter { return nil }
	_, err := wire.Module().Configure(&module.Env{})(core)
	if err == nil {
		t.Error("built without its limiters")
	}
}
