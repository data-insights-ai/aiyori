// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package featurestest

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// A fake replaces the module of its name in place; one that names no
// module panics instead of being skipped.
func TestAFakeReplacesItsModuleOrPanics(t *testing.T) {
	list := []module.Module{{Name: "a"}, {Name: "b", Schema: &module.Schema{}}}
	if got := replaced(list, []module.Module{{Name: "b"}}); len(got) != 2 || got[1].Name != "b" || got[1].Schema != nil {
		t.Errorf("replaced %+v", got)
	}
	defer func() {
		if recover() == nil {
			t.Error("a fake that names no module was skipped")
		}
	}()
	replaced(list, []module.Module{{Name: "c"}})
}
