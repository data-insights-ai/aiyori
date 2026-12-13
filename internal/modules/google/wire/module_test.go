// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/bds421/rho-kit/auth/oauth2/v2"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/wire"
)

// Without the connectors module, which keeps the installation's Google
// app and the people's Google connections, the module is not built; with
// it the module answers its operations, renews the grants and offers its
// service, to which other modules add their scopes.
func TestTheModuleNeedsTheConnectorsModule(t *testing.T) {
	if _, err := wire.Module().Configure(&module.Env{})(moduletest.Core(t)); err == nil {
		t.Error("built without the connectors module")
	}
	kept := connectors.NewService(connectors.Ports{Store: connectorstest.NewConnectors(), States: oauth2.NewMemoryStateStore(), Now: time.Now})
	var started []string
	core := moduletest.Core(t)
	core.Needed = map[string]any{connectors.ModuleName: kept}
	core.Background = func(name string, _ func(context.Context) error) { started = append(started, name) }
	m := wire.Module()
	p, err := m.Configure(&module.Env{})(core)
	if err != nil || p.API == nil || p.Status == nil || !slices.Equal(started, []string{"google-grants"}) {
		t.Errorf("provides %+v, started %v, %v", p, started, err)
	}
	if _, ok := p.Offers.(*google.Service); !ok {
		t.Errorf("offers %T", p.Offers)
	}
	if !slices.Equal(m.Needs, []string{connectors.ModuleName}) || len(m.Commands) != 1 {
		t.Errorf("needs %v, commands %v", m.Needs, m.Commands)
	}
}
