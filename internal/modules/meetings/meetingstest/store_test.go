// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetingstest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/meetingstest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	meetingstest.StoreContract(t, func(*testing.T) meetings.Store { return meetingstest.NewStore() })
}
