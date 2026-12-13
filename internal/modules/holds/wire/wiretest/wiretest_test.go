// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wiretest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/wire/wiretest"
)

// The module in memory is the module: its name and schema, and chat's
// port, which names no hold until one is made.
func TestTheModuleInMemoryIsTheModule(t *testing.T) {
	m := wiretest.Module()
	p, err := m.Configure(&module.Env{})(moduletest.Core(t))
	if m.Name != wire.Name || m.Schema == nil || err != nil || p.Ports.Holds == nil {
		t.Fatalf("module %s, provides %+v, %v", m.Name, p, err)
	}
	if held, err := p.Ports.Holds.Held(t.Context()); err != nil || len(held) != 0 {
		t.Errorf("held %v, %v", held, err)
	}
}
