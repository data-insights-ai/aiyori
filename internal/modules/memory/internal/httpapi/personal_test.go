// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
)

// keeping is the module's part on a store holding a note of person's and
// an action item they own, written an hour ago in channel; a legal hold
// keeps its message while *held, the part logs to log, and identity
// knows person as erased.
func keeping(t *testing.T, person, channel uuid.UUID, held *bool, log *slog.Logger) module.Personal {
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
		if *held {
			return ids, nil
		}
		return nil, nil
	}
	return httpapi.Personal(memory.NewService(store, nil, memorytest.Accounts{}, nil, memory.WithHolds(memorytest.HeldMessages(holds))), log, erased{person})
}

// A person's export holds their notes and the entries naming them, as the
// contract describes them; their erasure, after the core, takes the notes
// and their name, and leaves the entry to its channel.
func TestThePersonalPartExportsAndErasesNotesAndEntries(t *testing.T) {
	person := uuid.NewV7()
	part := keeping(t, person, uuid.NewV7(), new(bool), slog.Default())
	if part.Stage != module.StageData {
		t.Error("notes and entries only record the person: they erase after the core")
	}
	got := moduletest.Export(t, memory.ModuleName, part, person)
	if len(got.AgentNotes) != 1 || got.AgentNotes[0].Text != "short answers" || len(got.ChannelEntries) != 1 || got.ChannelEntries[0].Text != "ship it" {
		t.Fatalf("exported %+v, %+v", got.AgentNotes, got.ChannelEntries)
	}
	if err := part.Erase(t.Context(), module.Erasure{Person: person}); err != nil {
		t.Fatal(err)
	}
	if got := moduletest.Export(t, memory.ModuleName, part, person); len(got.AgentNotes) != 0 || len(got.ChannelEntries) != 0 {
		t.Errorf("after the erasure %+v, %+v", got.AgentNotes, got.ChannelEntries)
	}
}

// The sweep removes the entries of messages older than a channel's period,
// and a demo visitor's traces take the entries of its channels.
func TestThePersonalPartExpiresAndForgetsAVisitorsEntries(t *testing.T) {
	person, channel := uuid.NewV7(), uuid.NewV7()
	part := keeping(t, person, channel, new(bool), slog.Default())
	removed, err := part.Retain(t.Context(), module.Retention{Now: time.Now(), Expiries: []records.Expiry{{Before: time.Now().Add(-2 * time.Hour)}}})
	if err != nil || removed["entries"] != 0 {
		t.Fatalf("a younger entry expired: %v, %v", removed, err)
	}
	removed, err = part.Retain(t.Context(), module.Retention{Now: time.Now(), Expiries: []records.Expiry{{Before: time.Now()}}})
	if err != nil || removed["entries"] != 1 {
		t.Fatalf("removed %v, %v", removed, err)
	}
	part = keeping(t, person, channel, new(bool), slog.Default())
	if err := part.Traces(t.Context(), module.Erasure{Person: person, Visitor: true, Trace: records.VisitorTrace{Created: []uuid.UUID{channel}}}); err != nil {
		t.Fatal(err)
	}
	if got := moduletest.Export(t, memory.ModuleName, part, person); len(got.ChannelEntries) != 0 {
		t.Errorf("the visitor's channel keeps %+v", got.ChannelEntries)
	}
}

// pruneFails is a store whose pruning of rejections fails.
type pruneFails struct{ *memorytest.Store }

func (pruneFails) ForgetRejections(context.Context, time.Time) error {
	return errors.New("the database is slow")
}

// Every sweep prunes the rejections that outlived every run, once, by the
// sweep's time, also where no channel keeps messages for a period; a
// failing prune is reported and stops no entry's expiry.
func TestTheSweepPrunesRejectionsApartFromExpiry(t *testing.T) {
	now := time.Now()
	store := memorytest.NewStore()
	old := memory.Rejection{EntryID: uuid.NewV7(), WorkflowRunID: uuid.NewV7(), ChannelID: uuid.NewV7(), At: now.Add(-memory.KeepRejections - time.Hour)}
	recent := memory.Rejection{EntryID: uuid.NewV7(), WorkflowRunID: uuid.NewV7(), ChannelID: uuid.NewV7(), At: now.Add(-time.Hour)}
	for _, r := range []memory.Rejection{old, recent} {
		if err := store.InsertRejection(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}
	part := httpapi.Personal(memory.NewService(store, nil, memorytest.Accounts{}, nil), slog.Default(), erased{})
	_, err := part.Retain(t.Context(), module.Retention{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Rejection(t.Context(), old.EntryID); !errors.Is(err, memory.ErrNotFound) {
		t.Errorf("an old rejection after a sweep without expiries: %v; want it pruned", err)
	}
	if _, err := store.Rejection(t.Context(), recent.EntryID); err != nil {
		t.Errorf("a recent rejection: %v; want it kept", err)
	}

	failing := pruneFails{memorytest.NewStore()}
	at := now.Add(-time.Hour)
	if err := failing.InsertEntry(t.Context(), memory.Entry{ID: uuid.NewV7(), ChannelID: uuid.NewV7(), Kind: memory.KindDecision, State: memory.StateConfirmed,
		Text: "ship it", MessageID: uuid.NewV7(), MessageAt: at, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	holds := func(context.Context, []uuid.UUID) ([]uuid.UUID, error) { return nil, nil }
	service := memory.NewService(failing, nil, memorytest.Accounts{}, nil, memory.WithHolds(memorytest.HeldMessages(holds)))
	part = httpapi.Personal(service, slog.Default(), erased{})
	removed, err := part.Retain(t.Context(), module.Retention{Now: now, Expiries: []records.Expiry{{Before: now}}})
	if err == nil || removed["entries"] != 1 {
		t.Errorf("with a failing prune: removed %v, %v; want the entry expired and the error reported", removed, err)
	}
}

// An erasure leaves the person's name on an entry a legal hold keeps and
// logs how many it kept; the notes go all the same. Once the hold is
// released, the retention sweep erases the name.
func TestThePersonalPartNamesTheEntriesAHoldKeeps(t *testing.T) {
	person, held := uuid.NewV7(), true
	var logged bytes.Buffer
	part := keeping(t, person, uuid.NewV7(), &held, slog.New(slog.NewTextHandler(&logged, nil)))

	err := part.Erase(t.Context(), module.Erasure{Person: person})
	if err != nil {
		t.Fatal(err)
	}
	got := moduletest.Export(t, memory.ModuleName, part, person)
	if len(got.AgentNotes) != 0 || len(got.ChannelEntries) != 1 {
		t.Errorf("after the erasure %+v, %+v", got.AgentNotes, got.ChannelEntries)
	}
	if !strings.Contains(logged.String(), "legal hold") || !strings.Contains(logged.String(), "entries=1") {
		t.Errorf("logged %q", logged.String())
	}

	_, err = part.Retain(t.Context(), module.Retention{Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	got = moduletest.Export(t, memory.ModuleName, part, person)
	if len(got.ChannelEntries) != 1 {
		t.Errorf("the sweep under the hold took the name: %+v", got.ChannelEntries)
	}
	held = false
	_, err = part.Retain(t.Context(), module.Retention{Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	got = moduletest.Export(t, memory.ModuleName, part, person)
	if len(got.ChannelEntries) != 0 {
		t.Errorf("the sweep after the release kept the name: %+v", got.ChannelEntries)
	}
}

// erased is identity listing the accounts as erased; as identity's
// records do, it finds none of them by id.
type erased []uuid.UUID

func (e erased) ErasedAfter(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	ids := slices.DeleteFunc(slices.Clone(e), func(id uuid.UUID) bool { return id.Compare(after) <= 0 })
	slices.SortFunc(ids, uuid.UUID.Compare)
	return ids[:min(limit, len(ids))], nil
}

func (erased) AccountsOf(context.Context, []uuid.UUID) ([]identity.User, error) { return nil, nil }
