// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wiretest_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/wire/wiretest"
)

// The module in memory is the module: its name and schema, its service in
// the api, whose empty catalog lists only what comes with Aiyori, and its
// runtime in the work role.
func TestTheModuleInMemoryIsTheModule(t *testing.T) {
	m := wiretest.Module()
	p, err := m.Configure(&module.Env{})(moduletest.Core(t))
	service, ok := p.Offers.(*connectors.Service)
	if m.Name != wire.Name || m.Schema == nil || err != nil || !ok || p.API == nil {
		t.Fatalf("module %s, provides %+v, %v", m.Name, p, err)
	}
	admin := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin})
	if servers, err := service.Servers(admin); err != nil || len(servers) != 0 {
		t.Errorf("servers %+v, %v", servers, err)
	}
	w, err := m.Work(&module.Env{})(moduletest.Core(t))
	if _, ok := w.Offers.(*connectors.Runtime); err != nil || !ok {
		t.Errorf("works %+v, %v", w, err)
	}
}
