// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wiretest_test

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/draftstest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/wire/wiretest"
)

// The module in memory is the module: its name and schema, and what it
// provides.
func TestTheModuleInMemoryIsTheModule(t *testing.T) {
	m := wiretest.Module()
	if m.Name != wire.Name || m.Schema == nil {
		t.Errorf("module %+v", m)
	}
	core := moduletest.Core(t)
	core.Needed = map[string]any{
		drafts.ModuleName:    drafts.NewService(draftstest.NewStore(), core.ChatParts.Messages),
		reminders.ModuleName: reminders.NewService(reminderstest.NewStore(time.Now), core.Chat, core.Accounts()),
	}
	p, err := m.Configure(&module.Env{})(core)
	if err != nil || p.API == nil || !p.Personal.Keeps() {
		t.Errorf("provides %+v, %v", p, err)
	}
}
