// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasetstest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/datasetstest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	datasetstest.StoreContract(t, func(*testing.T) datasets.Store { return datasetstest.NewStore() })
}
