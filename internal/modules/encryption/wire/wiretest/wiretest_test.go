// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wiretest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/wire/wiretest"
)

// The module in memory is the module: its name and schema, and what it
// provides, chat's delivery service among it.
func TestTheModuleInMemoryIsTheModule(t *testing.T) {
	m := wiretest.Module()
	if m.Name != wire.Name || m.Schema == nil {
		t.Errorf("module %+v", m)
	}
	p, err := m.Configure(&module.Env{})(moduletest.Core(t))
	if err != nil || p.API == nil || p.Ports.Epochs == nil || !p.Personal.Keeps() {
		t.Errorf("provides %+v, %v", p, err)
	}
}
