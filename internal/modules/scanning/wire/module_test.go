// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/scanning/wire"
)

// The module calls out through the egress client and gives chat its
// scanner: a core without the client does not build it.
func TestTheModuleNeedsTheEgressClientAndGivesChatItsScanner(t *testing.T) {
	core := moduletest.Core(t)
	core.Egress = nil
	if _, err := wire.Module().Configure(&module.Env{})(core); err == nil {
		t.Error("built without the egress client")
	}
	p, err := wire.Module().Configure(&module.Env{})(moduletest.Core(t))
	if err != nil || p.Personal.Keeps() || p.API == nil || p.Ports.Scanner == nil {
		t.Errorf("provides %+v, %v", p, err)
	}
}

// The scanner's time is a setting, bounded by the scan queue's lease.
func TestTheTimeoutIsBounded(t *testing.T) {
	t.Setenv("SCANNING_TIMEOUT", "5m")
	env := &module.Env{}
	wire.Module().Configure(env)
	if env.Err() == nil {
		t.Error("a timeout past the lease was taken")
	}
}
