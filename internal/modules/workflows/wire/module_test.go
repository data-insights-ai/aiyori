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
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/jobs"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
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

// A decision on a proposal (memory's event) reaches the engine, which
// wakes the entry step that waits on it; a decision no run waits on
// wakes nothing.
func TestTheModuleHearsAProposalsDecision(t *testing.T) {
	m := wire.On(func(module.Core, *jobs.Queue) workflows.Store { return &workflowstest.Store{} })
	p, err := m.Configure(&module.Env{})(core(t))
	if err != nil {
		t.Fatal(err)
	}
	hear := p.Hears[module.CoreEvent(memory.EntryDecided)]
	if hear == nil {
		t.Fatal("the module does not hear channel-entry.decided")
	}
	err = hear(t.Context(), []byte(`{"type":"channel-entry.decided","messageId":"0193f0a0-0000-7000-8000-000000000001"}`))
	if err != nil {
		t.Errorf("hear: %v", err)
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
