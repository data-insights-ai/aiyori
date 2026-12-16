// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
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
// an action item they own, written an hour ago in channel; a legal hold
// keeps its message when held, and the part logs to log.
func keeping(t *testing.T, person, channel uuid.UUID, held bool, log *slog.Logger) module.Personal {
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
	holds := func(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
		if held {
			return ids, nil
		}
		return nil, nil
	}
	return httpapi.Personal(memory.NewService(store, nil, memorytest.Accounts{}, nil, memory.WithHolds(holds)), log)
}

// A person's export holds their notes and the entries naming them, as the
// contract describes them; their erasure, after the core, takes the notes
// and their name, and leaves the entry to its channel.
func TestThePersonalPartExportsAndErasesNotesAndEntries(t *testing.T) {
	person := uuid.NewV7()
	part := keeping(t, person, uuid.NewV7(), false, slog.Default())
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
	part := keeping(t, person, channel, false, slog.Default())
	removed, err := part.Retain(t.Context(), module.Retention{Now: time.Now(), Expiries: []records.Expiry{{Before: time.Now().Add(-2 * time.Hour)}}})
	if err != nil || removed["entries"] != 0 {
		t.Fatalf("a younger entry expired: %v, %v", removed, err)
	}
	removed, err = part.Retain(t.Context(), module.Retention{Now: time.Now(), Expiries: []records.Expiry{{Before: time.Now()}}})
	if err != nil || removed["entries"] != 1 {
		t.Fatalf("removed %v, %v", removed, err)
	}
	part = keeping(t, person, channel, false, slog.Default())
	if err := part.Traces(t.Context(), module.Erasure{Person: person, Visitor: true, Trace: records.VisitorTrace{Created: []uuid.UUID{channel}}}); err != nil {
		t.Fatal(err)
	}
	if got := moduletest.Export(t, memory.ModuleName, part, person); len(got.ChannelEntries) != 0 {
		t.Errorf("the visitor's channel keeps %+v", got.ChannelEntries)
	}
}

// An erasure leaves the person's name on an entry a legal hold keeps and
// logs how many it kept; the notes go all the same.
func TestThePersonalPartNamesTheEntriesAHoldKeeps(t *testing.T) {
	person := uuid.NewV7()
	var logged bytes.Buffer
	part := keeping(t, person, uuid.NewV7(), true, slog.New(slog.NewTextHandler(&logged, nil)))

	err := part.Erase(t.Context(), module.Erasure{Person: person})
	if err != nil {
		t.Fatal(err)
	}
	got := moduletest.Export(t, memory.ModuleName, part, person)
	if len(got.AssistantNotes) != 0 || len(got.ChannelEntries) != 1 {
		t.Errorf("after the erasure %+v, %+v", got.AssistantNotes, got.ChannelEntries)
	}
	if !strings.Contains(logged.String(), "legal hold") || !strings.Contains(logged.String(), "entries=1") {
		t.Errorf("logged %q", logged.String())
	}
}
