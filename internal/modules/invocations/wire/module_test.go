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
