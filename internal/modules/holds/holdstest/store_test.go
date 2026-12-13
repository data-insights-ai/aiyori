// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package holdstest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/holds"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/holdstest"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/export"
	"github.com/data-insights-ai/aiyori/internal/modules/holds/internal/members"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	holdstest.StoreContract(t, func(*testing.T) holds.Store {
		s, _ := holdstest.New()
		return s
	})
}

func TestTheFakeHoldsTheExportsContract(t *testing.T) {
	holdstest.ExportsContract(t, func(*testing.T) (export.Store, holds.Store) {
		s, x := holdstest.New()
		return x, s
	})
}

func TestTheFakeHoldsTheMembersContract(t *testing.T) {
	holdstest.MembersContract(t, func(*testing.T) members.Store { return &holdstest.MemberStore{} })
}
