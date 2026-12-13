// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package dictationtest_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/dictation"
	"github.com/data-insights-ai/aiyori/internal/modules/dictation/dictationtest"
)

func TestTheFakeHoldsTheStoreContract(t *testing.T) {
	dictationtest.StoreContract(t, func(*testing.T) dictation.Store { return &dictationtest.Store{} })
}

// The fake counts the saves, as the postgres store writes one event each.
func TestTheFakeCountsTheSaves(t *testing.T) {
	var s dictationtest.Store
	for range 2 {
		if err := s.Save(t.Context(), dictation.Config{Mode: dictation.ModeOff}); err != nil {
			t.Fatal(err)
		}
	}
	if s.Changes() != 2 {
		t.Errorf("changes %d", s.Changes())
	}
}

// The limiter allows each key its Max.
func TestTheLimiterCountsPerKey(t *testing.T) {
	l := dictationtest.Limiter{Max: 1}
	a, _, _ := l.Allow(t.Context(), "a")
	again, _, _ := l.Allow(t.Context(), "a")
	b, _, _ := l.Allow(t.Context(), "b")
	if !a || again || !b {
		t.Errorf("a %v, again %v, b %v", a, again, b)
	}
}
