// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"context"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/shares/wire"
)

// The module seals under SECRETS_KEK, derives from INTEGRATION_KEY and
// calls out through the egress client: a core without one does not build
// it; with them it starts the delivery worker and erases before chat.
func TestTheModuleNeedsItsKeysAndTheEgressClient(t *testing.T) {
	for name, drop := range map[string]func(*module.Core){
		"SECRETS_KEK": func(c *module.Core) { c.Secrets = nil }, "INTEGRATION_KEY": func(c *module.Core) { c.SecretOf = nil },
		"egress": func(c *module.Core) { c.Egress = nil },
	} {
		core := moduletest.Core(t)
		drop(&core)
		if _, err := wire.Module().Configure(&module.Env{})(core); err == nil {
			t.Errorf("built without %s", name)
		}
	}
	var started []string
	core := moduletest.Core(t)
	core.Background = func(name string, _ func(context.Context) error) { started = append(started, name) }
	if p, err := wire.Module().Configure(&module.Env{})(core); err != nil || p.Personal.Stage != module.StageActing || len(started) != 1 {
		t.Errorf("provides %+v, started %v, %v", p, started, err)
	}
}
