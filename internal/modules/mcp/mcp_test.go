// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mcp_test

import (
	"os"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/mcp"
)

// The module's fragment is named after it, as the module list requires.
func TestTheFragmentIsNamedAfterTheModule(t *testing.T) {
	if _, err := os.Stat("../../../api/modules/" + mcp.ModuleName + ".yaml"); err != nil {
		t.Error(err)
	}
}
