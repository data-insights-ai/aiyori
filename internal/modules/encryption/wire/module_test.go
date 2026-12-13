// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/encryption/wire"
)

// The module answers its operations, gives chat its delivery service and
// declares its personal data.
func TestTheModuleIsChatsDeliveryService(t *testing.T) {
	p, err := wire.Module().Configure(&module.Env{})(moduletest.Core(t))
	if err != nil || p.API == nil || p.Ports.Epochs == nil || !p.Personal.Keeps() {
		t.Errorf("provides %+v, %v", p, err)
	}
}
