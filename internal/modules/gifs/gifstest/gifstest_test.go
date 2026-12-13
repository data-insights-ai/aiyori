// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package gifstest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/gifs"
	"github.com/data-insights-ai/aiyori/internal/modules/gifs/gifstest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	gifstest.StoreContract(t, func(*testing.T) gifs.Store { return &gifstest.Store{} })
}

// The fake counts the saves, as the postgres store writes one event each.
func TestTheFakeCountsTheSaves(t *testing.T) {
	var s gifstest.Store
	for range 2 {
		if err := s.Save(t.Context(), gifs.Config{Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	if s.Changes() != 2 {
		t.Errorf("changes %d", s.Changes())
	}
}
