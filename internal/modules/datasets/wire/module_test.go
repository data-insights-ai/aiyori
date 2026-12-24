// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/wire"
)

// The module answers its operations, gives the workflows its service and
// the assistants their tool, and declares its personal data and limiter.
func TestTheModuleProvidesItsParts(t *testing.T) {
	m := wire.Module()
	core := moduletest.Core(t)
	core.Needed = map[string]any{connectors.ModuleName: new(connectors.Service)}
	p, err := m.Configure(&module.Env{})(core)
	if err != nil || p.API == nil || p.AssistantTools == nil || p.Proposals == nil || !p.Personal.Keeps() {
		t.Errorf("provides %+v, %v", p, err)
	}
	if _, ok := p.Offers.(*datasets.Service); !ok {
		t.Errorf("offers %T", p.Offers)
	}
	if len(m.Limits) != 1 || m.Limits[0].Name != datasets.SourceLimiter || m.Limits[0].Count != datasets.SourceCallsPerMinute {
		t.Errorf("limits %+v", m.Limits)
	}
}
