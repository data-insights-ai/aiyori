// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/wire"
)

// The module answers its operations and keeps a person's workflows,
// which it pauses before chat erases the person.
func TestTheModuleAnswersItsOperationsAndKeepsWhatAPersonOwns(t *testing.T) {
	p, err := wire.Module().Configure(&module.Env{})(moduletest.Core(t))
	if err != nil || p.API == nil || !p.Personal.Keeps() || p.Personal.Stage != module.StageActing {
		t.Errorf("provides %+v, %v", p, err)
	}
}
