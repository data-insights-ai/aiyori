// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/wire"
)

// core is a test core that offers the modules the workflows need.
func core(t *testing.T) module.Core {
	c := moduletest.Core(t)
	c.Needed = map[string]any{
		memory.ModuleName:    memory.NewService(memorytest.NewStore(), nil, nil, nil),
		reminders.ModuleName: reminders.NewService(reminderstest.NewStore(time.Now), nil, nil),
	}
	return c
}

// The module answers its operations and keeps a person's workflows,
// which it pauses before chat erases the person.
func TestTheModuleAnswersItsOperationsAndKeepsWhatAPersonOwns(t *testing.T) {
	p, err := wire.Module().Configure(&module.Env{})(core(t))
	if err != nil || p.API == nil || !p.Personal.Keeps() || p.Personal.Stage != module.StageActing {
		t.Errorf("provides %+v, %v", p, err)
	}
}

// Without a module its steps need, the module does not start.
func TestTheModuleNeedsTheModulesItsStepsUse(t *testing.T) {
	m := wire.Module()
	if len(m.Needs) == 0 {
		t.Fatal("the module needs nothing")
	}
	_, err := m.Configure(&module.Env{})(moduletest.Core(t))
	if err == nil || !strings.Contains(err.Error(), "Module.Needs") {
		t.Errorf("built without them: %v", err)
	}
}
