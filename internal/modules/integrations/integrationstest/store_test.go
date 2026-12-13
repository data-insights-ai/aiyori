// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrationstest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	integrationstest.StoreContract(t, func(*testing.T) integrations.Store { return integrationstest.NewStore() })
}
