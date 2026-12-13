// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package draftstest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/draftstest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	draftstest.StoreContract(t, func(*testing.T) drafts.Store { return draftstest.NewStore() })
}
