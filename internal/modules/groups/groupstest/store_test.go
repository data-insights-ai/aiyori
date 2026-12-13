// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package groupstest_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/groups"
	"github.com/data-insights-ai/aiyori/internal/modules/groups/groupstest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	groupstest.StoreContract(t, func(*testing.T) (groups.Store, groupstest.Rows) {
		return groupstest.NewStore(), groupstest.Rows{Account: uuid.NewV7, Provider: uuid.NewV7}
	})
}
