// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scanningtest

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/scanning"
)

// StoreContract is what every scanning.Store holds: this package's fake
// in its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store.
func StoreContract(t *testing.T, open func(t *testing.T) scanning.Store) {
	t.Run("nothing until a save, then the last save", func(t *testing.T) {
		s := open(t)
		if _, err := s.Config(t.Context()); !errors.Is(err, scanning.ErrNotFound) {
			t.Fatalf("before a save: %v, want ErrNotFound", err)
		}
		at := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
		first := scanning.Defaults()
		first.UpdatedBy, first.UpdatedAt = uuid.NewV7(), at
		second := scanning.Config{Mode: scanning.ModeICAP, URL: "icaps://scanner.example.com/avscan", MaxSize: 50 << 20,
			OverLimit: scanning.OverLimitRefuse, Unreachable: scanning.UnreachableRelease, ReleaseAfter: 2 * time.Hour,
			BackfillPerMinute: 120,
			UpdatedBy:         uuid.NewV7(), UpdatedAt: at.Add(time.Minute)}
		for _, c := range []scanning.Config{first, second} {
			if err := s.Save(t.Context(), c); err != nil {
				t.Fatal(err)
			}
		}
		got, err := s.Config(t.Context())
		if err != nil || !got.UpdatedAt.Equal(second.UpdatedAt) {
			t.Fatalf("after two saves: %+v, %v", got, err)
		}
		got.UpdatedAt = second.UpdatedAt
		if got != second {
			t.Errorf("after two saves: %+v, want %+v", got, second)
		}
	})
}
