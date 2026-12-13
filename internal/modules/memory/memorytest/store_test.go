// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	memorytest.StoreContract(t, func(*testing.T) memory.Store { return memorytest.NewStore() })
}
