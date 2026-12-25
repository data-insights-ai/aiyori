// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"iter"
	"log/slog"
	"slices"
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/httpapi"
)

// A sealed document through its operations: created, read without a text,
// objected to and listed in pages.
func TestTheSealedDocumentOperations(t *testing.T) {
	h := documentstest.NewHarness(t)
	handlers := httpapi.NewHandlers(h.Service)
	ada, _ := h.Member()
	channel := h.Channel(ada, "vault", chat.KindPrivate).ID
	h.Encrypted(channel)
	in := h.NewSealed(1)
	created, err := handlers.CreateSealedDocument(ada, api.CreateSealedDocumentRequestObject{ChannelId: types.UUID(channel), Body: &api.NewSealedDocument{
		DocumentId: types.UUID(in.DocumentID), MessageId: types.UUID(in.MessageID), Ciphertext: in.Ciphertext, Epoch: in.Epoch,
		Schema: in.Schema, Ref: types.UUID(in.Ref), Snapshot: in.Snapshot,
	}})
	apitest.Answer(t, created)
	if err != nil {
		t.Fatal(err)
	}
	id := types.UUID(in.DocumentID)
	send := func(kind api.SealedEntryKind) api.SealedDocumentEntry {
		t.Helper()
		e := documentstest.Sealed(in.DocumentID, documents.EntryKind(kind), 1, 1)
		sent, err := handlers.SendSealedDocumentEntry(ada, api.SendSealedDocumentEntryRequestObject{DocumentId: id, Body: &api.NewSealedDocumentEntry{
			Kind: kind, Version: e.Version, Ref: types.UUID(e.Ref), Schema: e.Schema, Epoch: e.Epoch, Sealed: e.Sealed,
		}})
		apitest.Answer(t, sent)
		if err != nil {
			t.Fatal(err)
		}
		return api.SealedDocumentEntry(sent.(api.SendSealedDocumentEntry200JSONResponse))
	}
	commit, objection := send(api.SealedEntryKindCommit), send(api.SealedEntryKindObjection)
	if commit.Version != 2 || objection.Version != 1 || objection.By == nil {
		t.Errorf("sent: %+v, %+v", commit, objection)
	}
	read, err := handlers.GetDocument(ada, api.GetDocumentRequestObject{DocumentId: id})
	apitest.Answer(t, read)
	if d := read.(api.GetDocument200JSONResponse); err != nil || d.Content != nil || d.Sealed == nil || !d.Sealed.Contested || d.Version != 2 {
		t.Errorf("read: %+v, %v", d, err)
	}
	one := 1
	page, err := handlers.ListSealedDocumentEntries(ada, api.ListSealedDocumentEntriesRequestObject{
		DocumentId: id, Params: api.ListSealedDocumentEntriesParams{Limit: &one},
	})
	apitest.Answer(t, page)
	if err != nil {
		t.Fatal(err)
	}
	next, err := handlers.ListSealedDocumentEntries(ada, api.ListSealedDocumentEntriesRequestObject{
		DocumentId: id, Params: api.ListSealedDocumentEntriesParams{Cursor: page.(api.ListSealedDocumentEntries200JSONResponse).NextCursor},
	})
	apitest.Answer(t, next)
	if got := next.(api.ListSealedDocumentEntries200JSONResponse); err != nil || len(got.Items) != 1 || got.Items[0].Version != 2 || got.NextCursor != nil {
		t.Errorf("the second page: %+v, %v", got, err)
	}
	against, err := handlers.ListSealedDocumentObjections(ada, api.ListSealedDocumentObjectionsRequestObject{
		DocumentId: id, Params: api.ListSealedDocumentObjectionsParams{Version: 1},
	})
	apitest.Answer(t, against)
	if got := against.(api.ListSealedDocumentObjections200JSONResponse); err != nil || len(got.Items) != 1 || got.NextCursor != nil {
		t.Errorf("objections: %+v, %v", got, err)
	}
}

// sealedByAda is a document of an encrypted channel with a commit and an
// objection, all sealed by ada.
func sealedByAda(t *testing.T) (h *documentstest.Harness, adaID uuid.UUID, in documents.NewSealed, channel uuid.UUID) {
	t.Helper()
	h = documentstest.NewHarness(t)
	ada, adaID := h.Member()
	channel = h.Channel(ada, "vault", chat.KindPrivate).ID
	h.Encrypted(channel)
	in = h.NewSealed(1)
	if _, err := h.Service.CreateSealed(ada, channel, in); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []documents.EntryKind{documents.EntryCommit, documents.EntryObjection} {
		if _, err := h.Service.SendSealed(ada, in.DocumentID, documentstest.Sealed(in.DocumentID, kind, 1, 1)); err != nil {
			t.Fatal(err)
		}
	}
	return h, adaID, in, channel
}

// A person's own export holds what their devices sealed, as ciphertext, and
// says of the document only that it is encrypted.
func TestThePersonalExportOfASealedDocument(t *testing.T) {
	h, adaID, in, _ := sealedByAda(t)
	got := moduletest.Export(t, documents.ModuleName, httpapi.Personal(h.Service, slog.Default(), nobody{}), adaID)
	if len(got.Documents) != 1 || got.Documents[0].Sealed == nil || got.Documents[0].Title != "encrypted" || len(got.DocumentChanges) != 0 {
		t.Errorf("documents %+v, changes %+v", got.Documents, got.DocumentChanges)
	}
	if len(got.SealedDocumentEntries) != 3 {
		t.Fatalf("entries %+v, want the snapshot, the commit and the objection", got.SealedDocumentEntries)
	}
	for _, e := range got.SealedDocumentEntries {
		if uuid.UUID(e.DocumentId) != in.DocumentID || len(e.Sealed) == 0 {
			t.Errorf("entry %+v", e)
		}
	}
}

// The export of a hold has a sealed document as the ciphertext it is, each
// line behind the one before.
func TestTheHoldsExportOfASealedDocument(t *testing.T) {
	h, adaID, _, channel := sealedByAda(t)
	held, after := httpapi.NewHeld(h.Service), ""
	var got []httpapi.HeldLine
	for {
		next, stop := iter.Pull2(held.HeldItems(t.Context(), chat.Hold{Channels: []uuid.UUID{channel}}, channel, after))
		item, err, ok := next()
		stop()
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		line := item.Value.(httpapi.HeldLine)
		if !slices.Contains(item.People, adaID) || line.Markdown != "" || line.Content != nil {
			t.Errorf("line %+v of %v", line, item.People)
		}
		got, after = append(got, line), item.Cursor
	}
	if len(got) != 4 || got[0].Type != "document" || !got[0].Encrypted {
		t.Fatalf("lines %+v, want the document and three entries", got)
	}
	for _, line := range got[1:] {
		if line.Type != "sealed" || line.Kind == "" || line.Ciphertext == "" || line.By != adaID {
			t.Errorf("a sealed entry: %+v", line)
		}
	}
}
