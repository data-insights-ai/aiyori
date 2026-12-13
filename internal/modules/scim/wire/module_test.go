// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wire_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/groupstest"
	"github.com/data-insights-ai/aiyori/internal/modules/scim/wire"
)

func TestTheModuleServesTheEndpointAndKeepsNothing(t *testing.T) {
	core := moduletest.Core(t)
	core.Needed = map[string]any{groups.ModuleName: groups.NewService(groups.Ports{Store: groupstest.NewStore()})}
	p, err := wire.Module().Configure(&module.Env{})(core)
	if err != nil {
		t.Fatal(err)
	}
	if p.Endpoint == nil || p.API == nil || p.Personal.Keeps() {
		t.Fatalf("provides %+v", p)
	}
	if _, err := p.Endpoint.Serve(module.Calls{}); err != nil {
		t.Fatal(err)
	}
}

func TestTheModuleNeedsTheGroups(t *testing.T) {
	if _, err := wire.Module().Configure(&module.Env{})(moduletest.Core(t)); err == nil {
		t.Fatalf("built without the groups: %v", err)
	}
}
