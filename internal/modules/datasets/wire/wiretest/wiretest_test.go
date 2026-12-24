// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wiretest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/wire/wiretest"
)

// The module in memory is the module: its name, schema and operations.
func TestTheModuleInMemoryIsTheModule(t *testing.T) {
	m := wiretest.Module()
	core := moduletest.Core(t)
	core.Needed = map[string]any{connectors.ModuleName: new(connectors.Service)}
	p, err := m.Configure(&module.Env{})(core)
	if m.Name != wire.Name || m.Schema == nil || err != nil || p.API == nil {
		t.Errorf("module %s, provides %+v, %v", m.Name, p, err)
	}
}
