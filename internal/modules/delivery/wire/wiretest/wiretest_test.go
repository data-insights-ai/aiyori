// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wiretest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/wire/wiretest"
)

// The module in memory is the module: its name and schema, notify's port,
// its operations and personal data.
func TestTheModuleInMemoryIsTheModule(t *testing.T) {
	m := wiretest.Module()
	p, err := m.Configure(&module.Env{})(moduletest.Core(t))
	if m.Name != wire.Name || m.Schema == nil || err != nil || p.Ports.Delivery == nil || p.API == nil || !p.Personal.Keeps() {
		t.Errorf("module %s, provides %+v, %v", m.Name, p, err)
	}
}
