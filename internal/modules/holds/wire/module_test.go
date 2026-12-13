// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"testing"

	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/wire"
)

// The module answers its operations, works its exports, declares its
// personal data and names the holds in force to chat and compliance in
// the api, and to chat in the work role; without SecretOf it fails.
func TestTheModuleProvidesItsPortInBothRoles(t *testing.T) {
	m := wire.Module()
	p, err := m.Configure(&module.Env{})(moduletest.Core(t))
	if err != nil || p.API == nil || len(p.Jobs) != 1 || !p.Personal.Keeps() {
		t.Fatalf("provides %+v, %v", p, err)
	}
	if _, ok := p.Ports.Holds.(interface {
		CustodianIn(ctx context.Context, person uuid.UUID) (int, error)
	}); !ok {
		t.Errorf("the port %T names no custodian an erasure keeps (compliance.Hold)", p.Ports.Holds)
	}
	works, err := module.BuildWork([]module.Module{m}, &module.Env{}, moduletest.Core(t))
	if err != nil || len(works) != 1 || works[0].Ports.Holds == nil {
		t.Errorf("work %+v, %v", works, err)
	}
	core := moduletest.Core(t)
	core.SecretOf = nil
	if _, err := m.Configure(&module.Env{})(core); err == nil {
		t.Error("built without SecretOf")
	}
}
