// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/wire"
)

// The module answers its operations, declares its personal data and the
// removal it emits, and offers its service in the api and its runtime in
// the work role, which works the imports.
func TestTheModuleOffersItsServiceAndItsRuntime(t *testing.T) {
	m := wire.Module()
	p, err := m.Configure(&module.Env{})(moduletest.Core(t))
	_, ok := p.Offers.(*connectors.Service)
	if _, emits := p.Emits[connectors.Removed]; err != nil || !ok || p.API == nil || !p.Personal.Keeps() || !emits {
		t.Errorf("provides %+v, %v", p, err)
	}
	w, err := m.Work(&module.Env{})(moduletest.Core(t))
	if _, ok := w.Offers.(*connectors.Runtime); err != nil || !ok || w.Register == nil {
		t.Errorf("works %+v, %v", w, err)
	}
}
