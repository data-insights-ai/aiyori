// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/contract"
)

func TestTheFakeHoldsTheStoreContracts(t *testing.T) {
	contract.Run(t, func(*testing.T) contract.Stores {
		s := chattest.NewStore()
		return contract.Stores{API: s, Work: s}
	})
}
