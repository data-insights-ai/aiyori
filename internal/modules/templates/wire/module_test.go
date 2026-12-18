// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

type skills struct{}

func (skills) CheckSkill(map[string][]byte) error { return nil }

// The module checks its parts with what workflows and assistant offer: a
// core without them does not build it; with them it keeps nothing.
func TestTheModuleNeedsTheOwnersOfItsParts(t *testing.T) {
	core := moduletest.Core(t)
	if _, err := wire.Module().Configure(&module.Env{})(core); err == nil {
		t.Error("built without workflows and assistant")
	}
	core.Needed = map[string]any{
		workflows.ModuleName: workflows.NewService(workflows.Ports{Store: &workflowstest.Store{}}),
		assistant.ModuleName: skills{},
	}
	p, err := wire.Module().Configure(&module.Env{})(core)
	if err != nil || p.Personal.Keeps() || p.API == nil {
		t.Errorf("provides %+v, %v", p, err)
	}
}
