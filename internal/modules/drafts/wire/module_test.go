// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/wire"
)

// The module answers its operations, declares its personal data and
// offers its service.
func TestTheModuleOffersItsService(t *testing.T) {
	p, err := wire.Module().Configure(&module.Env{})(moduletest.Core(t))
	if _, ok := p.Offers.(*drafts.Service); err != nil || !ok || p.API == nil || !p.Personal.Keeps() {
		t.Errorf("provides %+v, %v", p, err)
	}
}
