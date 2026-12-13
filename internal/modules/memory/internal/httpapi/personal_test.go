// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
)

// keeping is the module's part on a store holding a note of person's and
// an action item they own, written an hour ago in channel.
func keeping(t *testing.T, person, channel uuid.UUID) module.Personal {
	t.Helper()
	store := memorytest.NewStore()
	at := time.Now().Add(-time.Hour)
	note := memory.Note{ID: uuid.NewV7(), UserID: person, AssistantID: uuid.NewV7(), Text: "short answers", CreatedAt: at, UpdatedAt: at}
	err := store.InsertNote(t.Context(), note)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.InsertEntry(t.Context(), memory.Entry{ID: uuid.NewV7(), ChannelID: channel, Kind: memory.KindActionItem, State: memory.StateConfirmed,
		Text: "ship it", MessageID: uuid.NewV7(), MessageAt: at, OwnerID: person, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	noHolds := func(context.Context, []uuid.UUID) ([]uuid.UUID, error) { return nil, nil }
	return httpapi.Personal(memory.NewService(store, nil, memorytest.Accounts{}, nil, memory.WithHolds(noHolds)))
}

// A person's export holds their notes and the entries naming them, as the
// contract describes them; their erasure, after the core, takes the notes
// and their name, and leaves the entry to its channel.
func TestThePersonalPartExportsAndErasesNotesAndEntries(t *testing.T) {
	person := uuid.NewV7()
	part := keeping(t, person, uuid.NewV7())
	if part.Stage != module.StageData {
		t.Error("notes and entries only record the person: they erase after the core")
	}
	got := moduletest.Export(t, memory.ModuleName, part, person)
	if len(got.AssistantNotes) != 1 || got.AssistantNotes[0].Text != "short answers" || len(got.ChannelEntries) != 1 || got.ChannelEntries[0].Text != "ship it" {
		t.Fatalf("exported %+v, %+v", got.AssistantNotes, got.ChannelEntries)
	}
	if err := part.Erase(t.Context(), module.Erasure{Person: person}); err != nil {
		t.Fatal(err)
	}
	if got := moduletest.Export(t, memory.ModuleName, part, person); len(got.AssistantNotes) != 0 || len(got.ChannelEntries) != 0 {
		t.Errorf("after the erasure %+v, %+v", got.AssistantNotes, got.ChannelEntries)
	}
}

// The sweep removes the entries of messages older than a channel's period,
// and a demo visitor's traces take the entries of its channels.
func TestThePersonalPartExpiresAndForgetsAVisitorsEntries(t *testing.T) {
	person, channel := uuid.NewV7(), uuid.NewV7()
	part := keeping(t, person, channel)
	removed, err := part.Retain(t.Context(), module.Retention{Now: time.Now(), Expiries: []records.Expiry{{Before: time.Now().Add(-2 * time.Hour)}}})
	if err != nil || removed["entries"] != 0 {
		t.Fatalf("a younger entry expired: %v, %v", removed, err)
	}
	removed, err = part.Retain(t.Context(), module.Retention{Now: time.Now(), Expiries: []records.Expiry{{Before: time.Now()}}})
	if err != nil || removed["entries"] != 1 {
		t.Fatalf("removed %v, %v", removed, err)
	}
	part = keeping(t, person, channel)
	if err := part.Traces(t.Context(), module.Erasure{Person: person, Visitor: true, Trace: records.VisitorTrace{Created: []uuid.UUID{channel}}}); err != nil {
		t.Fatal(err)
	}
	if got := moduletest.Export(t, memory.ModuleName, part, person); len(got.ChannelEntries) != 0 {
		t.Errorf("the visitor's channel keeps %+v", got.ChannelEntries)
	}
}
