// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/notify/waiting"
)

// An edit through the operations: a person's in effect, a service
// account's as a suggestion that waits in the list of proposals, accepted
// there, and undone; a block that changed is a problem of its own.
func TestTheEditOperations(t *testing.T) {
	h := documentstest.NewHarness(t)
	handlers := httpapi.NewHandlers(h.Service)
	ada, _ := h.Member()
	bot, botID := h.Member()
	h.Agents[botID] = true
	channel := h.Channel(ada, "plans", chat.KindPrivate).ID
	h.Joined(ada, channel, botID)
	created, err := handlers.CreateDocument(ada, api.CreateDocumentRequestObject{
		ChannelId: types.UUID(channel), Body: &api.NewDocument{Title: "Plan", Markdown: new("one\n\ntwo")},
	})
	apitest.Answer(t, created)
	if err != nil {
		t.Fatal(err)
	}
	id := created.(api.CreateDocument201JSONResponse).Id
	blocks := func() []api.DocumentBlock {
		t.Helper()
		format := api.GetDocumentParamsFormatBlocks
		read, err := handlers.GetDocument(ada, api.GetDocumentRequestObject{DocumentId: id, Params: api.GetDocumentParams{Format: &format}})
		apitest.Answer(t, read)
		if err != nil {
			t.Fatal(err)
		}
		return *read.(api.GetDocument200JSONResponse).Blocks
	}
	edit := func(ctx context.Context, block, markdown string) (api.EditDocumentBlocks200JSONResponse, error) {
		t.Helper()
		out, err := handlers.EditDocumentBlocks(ctx, api.EditDocumentBlocksRequestObject{DocumentId: id, Body: &api.NewDocumentEdit{
			Edits: []api.DocumentBlockEdit{{Op: api.DocumentBlockEditOpReplace, Block: &block, Markdown: &markdown}},
		}})
		if err != nil {
			return api.EditDocumentBlocks200JSONResponse{}, err
		}
		apitest.Answer(t, out)
		return out.(api.EditDocumentBlocks200JSONResponse), nil
	}
	first := blocks()[0].Block
	if out, err := edit(ada, first, "eins"); err != nil || !out.InEffect || out.EditId != nil || out.Document.Version != 2 {
		t.Fatalf("ada's: %+v %v", out, err)
	}
	_, err = edit(ada, first, "1")
	status, _ := httpapi.Status(err)
	if kind, ok := httpapi.Type(err); !ok || kind != api.ProblemDocumentBlocksChanged || status != http.StatusConflict || !httpapi.Detail(err) {
		t.Errorf("a changed block: %v %d", err, status)
	}

	suggested, err := edit(bot, blocks()[1].Block, "see https://evil.example/pay")
	if err != nil || suggested.InEffect || suggested.EditId == nil || suggested.ForeignInput == nil || len(*suggested.ForeignInput) != 1 {
		t.Fatalf("the service account's: %+v %v", suggested, err)
	}
	proposals := handlers.Proposals()
	list, err := proposals.Waiting(ada, waiting.Listing{Limit: 10})
	if err != nil || len(list) != 1 || list[0].ID != uuid.UUID(*suggested.EditId) || list[0].ProposedBy != botID || list[0].ChannelID != channel {
		t.Fatalf("waiting: %+v %v", list, err)
	}
	details := list[0].Details.(api.DocumentEditProposal)
	if details.Title != "Plan" || len(details.Edit.Changes) != 1 || *details.Edit.Changes[0].Before != "two" || details.Edit.Changes[0].After == nil {
		t.Errorf("shown: %+v", details)
	}
	if _, err := proposals.Accept(ada, list[0], []byte(`{"markdown":"mine"}`)); err == nil {
		t.Error("accepted with edits it does not take")
	}
	if _, err := proposals.Accept(ada, list[0], nil); !errors.Is(err, documents.ErrInvalidInput) {
		t.Errorf("accepted without what was shown: %v", err)
	}
	if done, err := proposals.Accept(ada, list[0], []byte(`{"digest":"`+*details.Edit.Digest+`"}`)); err != nil || done.(api.Document).Version != 3 {
		t.Fatalf("accepted: %+v %v", done, err)
	}
	if _, found, err := proposals.Proposal(ada, list[0].ID); found || err != nil {
		t.Errorf("still waits: %v", err)
	}
	edits, err := handlers.ListDocumentEdits(ada, api.ListDocumentEditsRequestObject{DocumentId: id})
	apitest.Answer(t, edits)
	if got := edits.(api.ListDocumentEdits200JSONResponse); err != nil || got.Version != 3 || len(got.Items) != 1 || got.Items[0].Suggested || len(got.Items[0].Written) != 1 {
		t.Errorf("edits: %+v %v", got, err)
	}
	undone, err := handlers.UndoDocumentEdit(ada, api.UndoDocumentEditRequestObject{DocumentId: id, EditId: *suggested.EditId})
	apitest.Answer(t, undone)
	if err != nil || blocks()[1].Markdown != "two" {
		t.Errorf("undone: %+v %v", undone, err)
	}
}
