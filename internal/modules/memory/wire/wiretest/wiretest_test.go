// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wiretest_test

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/wire/wiretest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
)

// The module in memory is the module: its name and schema, and what it
// provides.
func TestTheModuleInMemoryIsTheModule(t *testing.T) {
	m := wiretest.Module()
	if m.Name != wire.Name || m.Schema == nil {
		t.Errorf("module %+v", m)
	}
	c := moduletest.Core(t)
	c.Needed = map[string]any{reminders.ModuleName: reminders.NewService(reminderstest.NewStore(time.Now), nil, nil)}
	p, err := m.Configure(&module.Env{})(c)
	if err != nil || p.API == nil || p.Offers == nil || !p.Personal.Keeps() {
		t.Errorf("provides %+v, %v", p, err)
	}
}
