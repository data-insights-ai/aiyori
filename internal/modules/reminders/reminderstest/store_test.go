// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reminderstest_test

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	reminderstest.StoreContract(t, func(*testing.T) reminders.Store { return reminderstest.NewStore(time.Now) })
}
