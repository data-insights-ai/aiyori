// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package deliverytest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/deliverytest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	deliverytest.StoreContract(t, func(*testing.T) delivery.Store { return deliverytest.NewStore() })
}
