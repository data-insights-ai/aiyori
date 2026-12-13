// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest/contract"
)

func TestTheFakeHoldsTheStoreContracts(t *testing.T) {
	contract.Run(t, func(*testing.T) contract.Store { return identitytest.NewStore() })
}
