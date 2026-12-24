// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/templates/wire/wiretest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// The module checks and applies its parts with what workflows and
// assistant offer: a core without them does not build it; with them it
// serves its operations and keeps a person's applied templates.
func TestTheModuleNeedsTheOwnersOfItsParts(t *testing.T) {
	core := moduletest.Core(t)
	if _, err := wire.Module().Configure(&module.Env{})(core); err == nil {
		t.Error("built without workflows and assistant")
	}
	core.Needed = map[string]any{
		workflows.ModuleName: workflows.NewService(workflows.Ports{Store: &workflowstest.Store{}}),
		assistant.ModuleName: assistant.NewService(nil, nil, nil, nil),
		datasets.ModuleName:  datasets.NewService(nil, nil, nil, nil),
		documents.ModuleName: documents.NewService(nil, nil, nil, nil),
	}
	m := wiretest.Module()
	p, err := m.Configure(&module.Env{})(core)
	if err != nil || !p.Personal.Keeps() || p.API == nil || m.Name != wire.Name || m.Schema == nil {
		t.Errorf("provides %+v, %v", p, err)
	}
}
