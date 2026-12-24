// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"testing"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/chat"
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
		e := documentstest.Sealed("", 1, 1)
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
