// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wiretest_test

import (
	"testing"
	"time"

	"github.com/bds421/rho-kit/auth/oauth2/v2"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/wire/wiretest"
)

// The module in memory is the module: its name and schema, its
// operations, the Zoom event endpoint and its part of a person's data.
func TestTheModuleInMemoryIsTheModule(t *testing.T) {
	m := wiretest.Module()
	core := moduletest.Core(t)
	core.Needed = map[string]any{
		connectors.ModuleName: connectors.NewService(connectors.Ports{
			Store: connectorstest.NewConnectors(), States: oauth2.NewMemoryStateStore(), Now: time.Now,
		}),
		google.ModuleName: google.NewService(google.Ports{}),
	}
	p, err := m.Configure(&module.Env{})(core)
	if m.Name != wire.Name || m.Schema == nil || err != nil || p.API == nil || p.Endpoint == nil || p.Endpoint.Verify == nil || !p.Personal.Keeps() {
		t.Errorf("module %s, provides %+v, %v", m.Name, p, err)
	}
}
