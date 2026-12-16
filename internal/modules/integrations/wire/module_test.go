// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"context"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/wire/wiretest"
)

// The module derives from INTEGRATION_KEY, seals under SECRETS_KEK,
// calls out through the egress client, answers a posted message as chat
// shows it and hands its webhooks to invocations: a core without one does
// not build it.
func TestTheModuleNeedsItsKeysTheEgressClientAndChatsMessages(t *testing.T) {
	for name, drop := range map[string]func(*module.Core){
		"SECRETS_KEK":     func(c *module.Core) { c.Secrets = nil },
		"INTEGRATION_KEY": func(c *module.Core) { c.SecretOf = nil },
		"egress":          func(c *module.Core) { c.Egress = nil },
		"messages":        func(c *module.Core) { c.Message = nil },
		"invocations":     func(c *module.Core) { c.Needed = nil },
	} {
		core := wiretest.Needing(moduletest.Core(t))
		drop(&core)
		if _, err := wire.Module().Configure(&module.Env{})(core); err == nil {
			t.Errorf("built without %s", name)
		}
	}
}

// The module in memory is the module: its schema and operations, the
// incoming webhook's route, what it hears, its delivery worker and its part of a person's data,
// erased before chat.
func TestTheModuleInMemoryIsTheModule(t *testing.T) {
	var started []string
	core := wiretest.Needing(moduletest.Core(t))
	core.Background = func(name string, _ func(context.Context) error) { started = append(started, name) }
	m := wiretest.Module()
	p, err := m.Configure(&module.Env{})(core)
	if m.Name != wire.Name || m.Schema == nil || err != nil || p.API == nil || p.Endpoint == nil || p.Endpoint.Verify == nil || len(p.Hears) != 4 ||
		len(started) != 1 || p.Personal.Stage != module.StageActing || !p.Personal.Keeps() {
		t.Errorf("module %s, provides %+v, started %v, %v", m.Name, p, started, err)
	}
}
