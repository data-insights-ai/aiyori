// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scanningtest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/scanning"
	"github.com/data-insights-ai/aiyori/internal/modules/scanning/scanningtest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	scanningtest.StoreContract(t, func(*testing.T) scanning.Store { return &scanningtest.Store{} })
}

// The fake counts the saves, as the postgres store writes one event each.
func TestTheFakeCountsTheSaves(t *testing.T) {
	var s scanningtest.Store
	for range 2 {
		if err := s.Save(t.Context(), scanning.Defaults()); err != nil {
			t.Fatal(err)
		}
	}
	if s.Changes() != 2 {
		t.Errorf("changes %d", s.Changes())
	}
}
