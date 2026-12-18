// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/module"
)

type callee struct{}

// A needed module's offer comes as its type; one that is missing, nil or
// of another type fails the same way.
func TestANeededModuleOffersItsServiceOrTheBuildFails(t *testing.T) {
	offer := &callee{}
	got, err := module.Need[*callee](module.Core{Needed: map[string]any{"callee": offer}}, "callee")
	if err != nil || got != offer {
		t.Fatalf("got %v, %v", got, err)
	}
	for name, needed := range map[string]map[string]any{
		"missing":       {},
		"nil":           {"callee": (*callee)(nil)},
		"of other type": {"callee": "service"},
	} {
		got, err := module.Need[*callee](module.Core{Needed: needed}, "callee")
		if err == nil || got != nil {
			t.Errorf("%s: got %v, %v", name, got, err)
		}
	}
}
