// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package featurestest_test

import (
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/app/features/featurestest"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
)

func names(list []module.Module) []string {
	var out []string
	for _, m := range list {
		out = append(out, m.Name)
	}
	return out
}

// The test list is the module list, module for module and in its order,
// and builds on a core of fakes; a wiretest replaces a module, never adds one.
func TestTheTestListIsTheModuleList(t *testing.T) {
	if got, want := names(featurestest.List()), names(features.List()); !slices.Equal(got, want) {
		t.Errorf("modules %v, the list has %v", got, want)
	}
	if _, err := module.BuildAll(featurestest.List(), &module.Env{}, moduletest.Core(t)); err != nil {
		t.Fatal(err)
	}
}
