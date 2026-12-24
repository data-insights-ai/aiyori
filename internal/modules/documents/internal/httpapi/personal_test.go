// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"iter"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/httpapi"
)

// nobody is identity without an erased account.
type nobody struct{}

func (nobody) ErasedAfter(context.Context, uuid.UUID, int) ([]uuid.UUID, error) { return nil, nil }

func (nobody) AccountsOf(context.Context, []uuid.UUID) ([]identity.User, error) { return nil, nil }

// versioned is a document of ada's, whose text a version is kept of and
// which an edit for them waits in.
func versioned(t *testing.T) (h *documentstest.Harness, ada uuid.UUID, d documents.Text) {
	h = documentstest.NewHarness(t)
	ctx, ada := h.Member()
	d = h.Document(ctx, h.Channel(ctx, "plans", chat.KindPrivate).ID, "Plan")
	h.Send(ctx, d.ID, documentstest.Typing(0, "hello"))
	h.Now = h.Now.Add(time.Hour)
	kept, err := h.Service.SaveVersions(t.Context())
	if err != nil || kept != 1 {
		t.Fatalf("kept %d versions: %v", kept, err)
	}
	bot, botID := h.Member()
	h.Agents[botID] = true
	h.Joined(ctx, d.ChannelID, botID)
	if _, err := h.Service.Edit(bot, documents.NewEdit{
		DocumentID: d.ID, Ref: uuid.NewV7(), Run: documents.Run{For: ada, Propose: true},
		Edits: []documents.BlockEdit{{Op: documents.OpAppend, Markdown: "hello too"}},
	}); err != nil {
		t.Fatal(err)
	}
	return h, ada, d
}

// A person's export holds their documents, commits and versions as the
// contract describes them; an erasure names what a hold keeps, and the
// sweep removes what expired.
func TestThePersonalPart(t *testing.T) {
	h, ada, d := versioned(t)
	log := &bytes.Buffer{}
	part := httpapi.Personal(h.Service, slog.New(slog.NewTextHandler(log, nil)), nobody{})
	got := moduletest.Export(t, documents.ModuleName, part, ada)
	if len(got.Documents) != 1 || len(got.DocumentChanges) != 1 || len(got.DocumentVersions) != 1 || uuid.UUID(got.DocumentVersions[0].DocumentId) != d.ID ||
		len(got.DocumentEdits) != 1 || !got.DocumentEdits[0].Asked || !got.DocumentEdits[0].Suggested {
		t.Errorf("export: %+v %+v %+v %+v", got.Documents, got.DocumentChanges, got.DocumentVersions, got.DocumentEdits)
	}
	h.Holds.Now = chat.Held{{Channels: []uuid.UUID{d.ChannelID}}}
	if err := part.Erase(t.Context(), module.Erasure{Person: ada}); err != nil || !strings.Contains(log.String(), "documents=1") {
		t.Errorf("erasing under a hold: %v, log %s", err, log)
	}
	h.Holds.Now = nil
	if err := part.Erase(t.Context(), module.Erasure{Person: ada}); err != nil {
		t.Fatal(err)
	}
	got = moduletest.Export(t, documents.ModuleName, part, ada)
	if len(got.Documents)+len(got.DocumentChanges)+len(got.DocumentVersions)+len(got.DocumentEdits) != 0 {
		t.Errorf("once erased: %+v", got)
	}
	h.Now = h.Now.Add(time.Hour)
	removed, err := part.Retain(t.Context(), module.Retention{Now: h.Now, Expiries: []records.Expiry{{Before: h.Now}}})
	if err != nil || removed["documents"] != 1 {
		t.Errorf("retention: %v %v", removed, err)
	}
}

// A demo visitor's documents go with their messages.
func TestTheTracesOfAVisitor(t *testing.T) {
	h, ada, d := versioned(t)
	part := httpapi.Personal(h.Service, slog.Default(), nobody{})
	trace := records.VisitorTrace{Messages: []uuid.UUID{d.MessageID}}
	if err := part.Traces(t.Context(), module.Erasure{Person: ada, Visitor: true, Trace: trace}); err != nil {
		t.Fatal(err)
	}
	if left, err := h.Service.CreatedBy(t.Context(), ada); err != nil || len(left) != 0 {
		t.Errorf("left: %+v %v", left, err)
	}
}

// Each line of the hold's export says what it is and names its people.
func TestTheHoldsExport(t *testing.T) {
	h, ada, d := versioned(t)
	held := httpapi.NewHeld(h.Service)
	hold := chat.Hold{Custodians: []uuid.UUID{ada}}
	channels, err := held.HeldConversations(t.Context(), hold)
	if err != nil || !slices.Equal(channels, []uuid.UUID{d.ChannelID}) || held.HeldFile() != "documents.jsonl" {
		t.Errorf("conversations %v %v in %s", channels, err, held.HeldFile())
	}
	want := []string{`"type":"document"`, `"type":"version"`, `"type":"commit"`, `"type":"edit"`}
	// Each is asked for behind the one before, as an export in parts does.
	for after := ""; len(want) > 0; {
		next, stop := iter.Pull2(held.HeldItems(t.Context(), hold, d.ChannelID, after))
		item, err, ok := next()
		stop()
		if !ok {
			t.Fatalf("nothing behind %q, want %v", after, want)
		}
		if err != nil {
			t.Fatal(err)
		}
		line, err := json.Marshal(item.Value)
		if err != nil || len(want) == 0 || !strings.Contains(string(line), want[0]) || !strings.Contains(string(line), "hello") ||
			!strings.Contains(string(line), d.ID.String()) || !slices.Contains(item.People, ada) {
			t.Fatalf("line %s of %v, %v; want %v", line, item.People, err, want)
		}
		want, after = want[1:], item.Cursor
		if len(want) == 0 {
			for item, err := range held.HeldItems(t.Context(), hold, d.ChannelID, after) {
				t.Errorf("after the last: %+v %v", item, err)
			}
		}
	}
	for _, err := range held.HeldItems(t.Context(), hold, d.ChannelID, "nonsense") {
		if err == nil {
			t.Error("a cursor of nothing was taken")
		}
	}
}
