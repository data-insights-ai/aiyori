// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package wiretest_test

import (
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/features/featurestest"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/wire"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/wire/wiretest"
)

// The module in memory is the module: its name and schema, and in the
// module list on fakes its operations, personal data, answer queue and
// endpoint, built with the modules it needs.
func TestTheModuleInMemoryIsTheModule(t *testing.T) {
	if m := wiretest.Module(); m.Name != wire.Name || m.Schema == nil {
		t.Fatalf("module %+v", m)
	}
	built, err := module.BuildAll(featurestest.List(), &module.Env{}, moduletest.Core(t))
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(built, func(b module.Built) bool { return b.Name == wire.Name })
	if i < 0 {
		t.Fatal("the list builds no assistant module")
	}
	if p := built[i].Provides; p.API == nil || !p.Personal.Keeps() || p.Ports.Answers == nil || p.Endpoint == nil {
		t.Errorf("provides %+v", p)
	}
}
