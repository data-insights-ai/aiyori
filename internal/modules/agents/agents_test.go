// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package agents_test

import (
	"os"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/agents"
)

// The module's name is its fragment's, which lists its endpoints.
func TestTheNameIsTheFragments(t *testing.T) {
	if _, err := os.Stat("../../../api/modules/" + agents.ModuleName + ".yaml"); err != nil {
		t.Errorf("no fragment for %s: %v", agents.ModuleName, err)
	}
}
