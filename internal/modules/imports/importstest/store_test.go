// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package importstest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/imports"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/importstest"
	"github.com/data-insights-ai/aiyori/internal/modules/imports/internal/people"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	importstest.StoreContract(t, func(*testing.T) (imports.Store, importstest.Told) {
		s := importstest.NewStore()
		return s, func() (int, int) { return len(s.Events()), len(s.TakeQueued()) }
	})
}

func TestTheFakeHoldsThePeopleContract(t *testing.T) {
	importstest.PeopleContract(t, func(*testing.T) (imports.Store, people.Store) {
		s := importstest.NewStore()
		return s, s.People()
	})
}
