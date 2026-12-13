// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/wire"
)

// The module answers its operations, declares its personal data and
// implements chat's Groups port.
func TestTheModuleImplementsChatsGroupsPort(t *testing.T) {
	p, err := wire.Module().Configure(&module.Env{})(moduletest.Core(t))
	if err != nil || p.Ports.Groups == nil || p.API == nil || !p.Personal.Keeps() {
		t.Errorf("provides %+v, %v", p, err)
	}
}
