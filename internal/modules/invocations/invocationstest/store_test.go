// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocationstest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/invocationstest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	invocationstest.StoreContract(t, func(*testing.T) invocations.Store { return invocationstest.NewStore() })
}

func TestTheFakeHoldsTheWorkContract(t *testing.T) {
	invocationstest.WorkContract(t, func(*testing.T) (invocations.Store, invocations.Store) {
		s := invocationstest.NewStore()
		return s, s
	})
}
