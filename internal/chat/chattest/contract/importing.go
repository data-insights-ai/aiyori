// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// importingCases are what an importing.Store finds of the messages an
// import brought.
var importingCases = cases{
	{"the imported messages around a position are found", importedAround},
}

func importedAround(t *testing.T, s Store) {
	ctx, ada := t.Context(), uuid.NewV7()
	c, other := channel(t, s, chat.KindPublic, "general", ada, 1), channel(t, s, chat.KindPublic, "other", ada, 1)
	imported := func(channelID uuid.UUID, minute int) chat.Message {
		t.Helper()
		m := chat.Message{ID: uuid.NewV7(), ChannelID: channelID, AuthorID: ada, CreatedAt: at(minute), Imported: true}
		if err := s.InsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	first, second := imported(c.ID, 2), imported(c.ID, 3)
	gone, written, last := post(t, s, c.ID, ada, uuid.UUID{}, 4), post(t, s, c.ID, ada, uuid.UUID{}, 5), post(t, s, c.ID, ada, uuid.UUID{}, 6)
	imported(other.ID, 7)
	if err := s.MarkDeleted(ctx, gone.ID, at(8)); err != nil {
		t.Fatal(err)
	}
	if id, ok := mustTwo(s.NewestImportedBefore(ctx, c.ID, last.ID))(t); !ok || id != second.ID {
		t.Errorf("the newest imported before the last: %v, %v", id, ok)
	}
	if id, ok := mustTwo(s.NewestImportedBefore(ctx, c.ID, second.ID))(t); !ok || id != first.ID {
		t.Errorf("the newest imported before the second: %v, %v", id, ok)
	}
	if _, ok := mustTwo(s.NewestImportedBefore(ctx, c.ID, first.ID))(t); ok {
		t.Error("an imported one before the first")
	}
	if id, ok := mustTwo(s.FirstNotImportedAfter(ctx, c.ID, first.ID))(t); !ok || id != written.ID {
		t.Errorf("the first not imported after the first, the deleted one aside: %v, %v", id, ok)
	}
	if _, ok := mustTwo(s.FirstNotImportedAfter(ctx, c.ID, last.ID))(t); ok {
		t.Error("one not imported after the last")
	}
}
