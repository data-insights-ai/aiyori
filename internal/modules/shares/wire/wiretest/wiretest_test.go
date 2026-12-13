// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wiretest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/shares/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/shares/wire/wiretest"
)

// The module in memory is the module: its name and schema, its
// operations, the routes the other side calls, what it hears and its part
// of a person's data.
func TestTheModuleInMemoryIsTheModule(t *testing.T) {
	m := wiretest.Module()
	p, err := m.Configure(&module.Env{})(moduletest.Core(t))
	if m.Name != wire.Name || m.Schema == nil || err != nil ||
		p.API == nil || p.Endpoint == nil || p.Endpoint.Verify == nil || len(p.Hears) != 4 || !p.Personal.Keeps() {
		t.Errorf("module %s, provides %+v, %v", m.Name, p, err)
	}
}
