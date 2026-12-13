// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scim_test

import (
	"os"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/scim"
)

func TestTheModuleIsNamedAsItsFragment(t *testing.T) {
	if _, err := os.Stat("../../../api/modules/" + scim.ModuleName + ".yaml"); err != nil {
		t.Fatal(err)
	}
}
