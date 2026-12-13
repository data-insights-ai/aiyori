// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package emojitest

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/emoji"
)

// StoreContract is what every emoji.Store holds: this package's fake in
// its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store and
// how many emoji.EventChanged it wrote so far.
func StoreContract(t *testing.T, open func(t *testing.T) (emoji.Store, func() int)) {
	t.Run("names are unique, lists go by name, each change writes its event", func(t *testing.T) {
		s, events := open(t)
		changes(t, s, events)
	})
}

func changes(t *testing.T, s emoji.Store, events func() int) {
	ctx := t.Context()
	ada, bob := uuid.NewV7(), uuid.NewV7()
	at := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	shipit := emoji.CustomEmoji{ID: uuid.NewV7(), Name: "shipit", ContentType: "image/gif", Animated: true, CreatedBy: ada, CreatedAt: at}
	party := emoji.CustomEmoji{ID: uuid.NewV7(), Name: "party-parrot", ContentType: "image/png", CreatedBy: bob, CreatedAt: at}
	for _, e := range []emoji.CustomEmoji{shipit, party} {
		if err := s.Insert(ctx, e, roomy); err != nil {
			t.Fatal(err)
		}
	}
	// room hears how many there are and how many the creator added, and
	// its refusal stores nothing.
	full := errors.New("full")
	var total, byAda int
	more := emoji.CustomEmoji{ID: uuid.NewV7(), Name: "more", ContentType: "image/png", CreatedBy: ada, CreatedAt: at}
	err := s.Insert(ctx, more, func(t, by int) error { total, byAda = t, by; return full })
	if !errors.Is(err, full) || total != 2 || byAda != 1 {
		t.Errorf("a refused insert: %v, room asked with %d and %d, want 2 and 1", err, total, byAda)
	}
	if _, err := s.ByName(ctx, "more"); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("the refused one: %v, want ErrNotFound", err)
	}
	again := shipit
	again.ID = uuid.NewV7()
	if err := s.Insert(ctx, again, roomy); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("a taken name: %v, want ErrConflict", err)
	}
	if got, err := s.ByName(ctx, "shipit"); err != nil || !got.CreatedAt.Equal(at) || got.ID != shipit.ID || !got.Animated ||
		got.CreatedBy != ada || got.ContentType != "image/gif" {
		t.Errorf("by name: %+v, %v", got, err)
	}
	if list, err := s.List(ctx); err != nil || len(list) != 2 || list[0].Name != "party-parrot" {
		t.Errorf("list: %+v, %v", list, err)
	}
	if mine, err := s.By(ctx, ada); err != nil || len(mine) != 1 || mine[0].ID != shipit.ID {
		t.Errorf("Ada's: %+v, %v", mine, err)
	}
	if n, err := s.Delete(ctx, []uuid.UUID{uuid.NewV7()}); err != nil || n != 0 {
		t.Errorf("deleting none: %d, %v", n, err)
	}
	if n, err := s.Delete(ctx, []uuid.UUID{shipit.ID, uuid.NewV7()}); err != nil || n != 1 {
		t.Fatalf("delete: %d, %v", n, err)
	}
	if _, err := s.ByName(ctx, "shipit"); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("deleted: %v, want ErrNotFound", err)
	}
	if n := events(); n != 3 {
		t.Errorf("%d events, want one per change", n)
	}
}

// roomy lets every insert in.
func roomy(int, int) error { return nil }
