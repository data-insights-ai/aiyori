// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notifytest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	notifytest.StoreContract(t, func(*testing.T) notifytest.Stores { return notifytest.NewStore() })
}
