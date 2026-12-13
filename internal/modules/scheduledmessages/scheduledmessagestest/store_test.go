// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessagestest_test

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/scheduledmessagestest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	scheduledmessagestest.StoreContract(t, func(*testing.T) scheduledmessages.Store { return scheduledmessagestest.NewStore(time.Now) })
}
