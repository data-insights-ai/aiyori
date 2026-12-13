// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package gifstest

import (
	"bytes"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/gifs"
)

// StoreContract is what every gifs.Store holds: this package's fake in
// its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store.
func StoreContract(t *testing.T, open func(t *testing.T) gifs.Store) {
	t.Run("nothing until a save, then the last save", func(t *testing.T) {
		s := open(t)
		if _, err := s.Config(t.Context()); !errors.Is(err, gifs.ErrNotFound) {
			t.Fatalf("before a save: %v, want ErrNotFound", err)
		}
		at := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
		first := gifs.Config{Provider: "giphy", SealedKey: []byte("sealed"), UpdatedBy: uuid.NewV7(), UpdatedAt: at}
		second := gifs.Config{Enabled: true, Provider: "giphy", SealedKey: []byte("sealed again"), UpdatedBy: uuid.NewV7(), UpdatedAt: at.Add(time.Minute)}
		for _, c := range []gifs.Config{first, second} {
			if err := s.Save(t.Context(), c); err != nil {
				t.Fatal(err)
			}
		}
		got, err := s.Config(t.Context())
		if err != nil || !got.Enabled || got.Provider != second.Provider || !bytes.Equal(got.SealedKey, second.SealedKey) ||
			got.UpdatedBy != second.UpdatedBy || !got.UpdatedAt.Equal(second.UpdatedAt) {
			t.Errorf("after two saves: %+v, %v", got, err)
		}
	})
}
