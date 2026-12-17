// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/wire/wiretest"
)

// The export has nothing of the module's, and erasing a person who
// created no webhook succeeds.
func TestThePersonalPartExportsNothing(t *testing.T) {
	p, err := wiretest.Module().Configure(&module.Env{})(wiretest.Needing(moduletest.Core(t)))
	if err != nil {
		t.Fatal(err)
	}
	moduletest.Export(t, "integrations", p.Personal, uuid.NewV7())
	if err := p.Personal.Erase(t.Context(), module.Erasure{Person: uuid.NewV7()}); err != nil {
		t.Fatal(err)
	}
}
