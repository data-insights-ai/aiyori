// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documentstest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	documentstest.StoreContract(t, func(*testing.T) documents.Store { return documentstest.NewStore() })
}
