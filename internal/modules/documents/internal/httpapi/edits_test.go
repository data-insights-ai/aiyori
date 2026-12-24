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

// operations are the handlers of a document "one", "two" of ada's, in a
// channel with a service account.
type operations struct {
	*testing.T
	handlers       *httpapi.Handlers
	ada, bot       context.Context
	channel, botID uuid.UUID
	id             types.UUID
}

func newOperations(t *testing.T) *operations {
	t.Helper()
	h := documentstest.NewHarness(t)
	o := &operations{T: t, handlers: httpapi.NewHandlers(h.Service)}
	o.ada, _ = h.Member()
	o.bot, o.botID = h.Member()
	h.Agents[o.botID] = true
	o.channel = h.Channel(o.ada, "plans", chat.KindPrivate).ID
	h.Joined(o.ada, o.channel, o.botID)
	created, err := o.handlers.CreateDocument(o.ada, api.CreateDocumentRequestObject{
		ChannelId: types.UUID(o.channel), Body: &api.NewDocument{Title: "Plan", Markdown: new("one\n\ntwo")},
	})
	apitest.Answer(t, created)
	if err != nil {
		t.Fatal(err)
	}
	o.id = created.(api.CreateDocument201JSONResponse).Id
	return o
}

func (o *operations) blocks() []api.DocumentBlock {
	o.Helper()
	format := api.GetDocumentParamsFormatBlocks
	read, err := o.handlers.GetDocument(o.ada, api.GetDocumentRequestObject{DocumentId: o.id, Params: api.GetDocumentParams{Format: &format}})
	apitest.Answer(o.T, read)
	if err != nil {
		o.Fatal(err)
	}
	return *read.(api.GetDocument200JSONResponse).Blocks
}

func (o *operations) edit(ctx context.Context, block, markdown string) (api.EditDocumentBlocks200JSONResponse, error) {
	o.Helper()
	out, err := o.handlers.EditDocumentBlocks(ctx, api.EditDocumentBlocksRequestObject{DocumentId: o.id, Body: &api.NewDocumentEdit{
		Edits: []api.DocumentBlockEdit{{Op: api.DocumentBlockEditOpReplace, Block: &block, Markdown: &markdown}},
	}})
	if err != nil {
		return api.EditDocumentBlocks200JSONResponse{}, err
	}
	apitest.Answer(o.T, out)
	return out.(api.EditDocumentBlocks200JSONResponse), nil
}

// A person's edit through the operation is in effect; a block that changed
// is a problem of its own.
func TestAPersonsEditIsInEffect(t *testing.T) {
	o := newOperations(t)
	first := o.blocks()[0].Block
	if out, err := o.edit(o.ada, first, "eins"); err != nil || !out.InEffect || out.EditId != nil || out.Document.Version != 2 {
		t.Fatalf("ada's: %+v %v", out, err)
	}
	_, err := o.edit(o.ada, first, "1")
	status, _ := httpapi.Status(err)
	if kind, ok := httpapi.Type(err); !ok || kind != api.ProblemDocumentBlocksChanged || status != http.StatusConflict || !httpapi.Detail(err) {
		t.Errorf("a changed block: %v %d", err, status)
	}
}

// A service account's edit waits as a suggestion in the list of proposals,
// is accepted there and undone.
func TestAServiceAccountsEditIsASuggestion(t *testing.T) {
	o := newOperations(t)
	suggested, err := o.edit(o.bot, o.blocks()[1].Block, "see https://evil.example/pay")
	if err != nil || suggested.InEffect || suggested.EditId == nil || suggested.ForeignInput == nil || len(*suggested.ForeignInput) != 1 {
		t.Fatalf("the service account's: %+v %v", suggested, err)
	}
	proposals := o.handlers.Proposals()
	list, err := proposals.Waiting(o.ada, waiting.Listing{Limit: 10})
	if err != nil || len(list) != 1 || list[0].ID != uuid.UUID(*suggested.EditId) || list[0].ProposedBy != o.botID || list[0].ChannelID != o.channel {
		t.Fatalf("waiting: %+v %v", list, err)
	}
	details := list[0].Details.(api.DocumentEditProposal)
	if details.Title != "Plan" || len(details.Edit.Changes) != 1 || *details.Edit.Changes[0].Before != "two" || details.Edit.Changes[0].After == nil {
		t.Errorf("shown: %+v", details)
	}
	if _, err := proposals.Accept(o.ada, list[0], []byte(`{"markdown":"mine"}`)); err == nil {
		t.Error("accepted with edits it does not take")
	}
	if _, err := proposals.Accept(o.ada, list[0], nil); !errors.Is(err, documents.ErrInvalidInput) {
		t.Errorf("accepted without what was shown: %v", err)
	}
	if done, err := proposals.Accept(o.ada, list[0], []byte(`{"digest":"`+*details.Edit.Digest+`"}`)); err != nil || done.(api.Document).Version != 2 {
		t.Fatalf("accepted: %+v %v", done, err)
	}
	if _, found, err := proposals.Proposal(o.ada, list[0].ID); found || err != nil {
		t.Errorf("still waits: %v", err)
	}
	edits, err := o.handlers.ListDocumentEdits(o.ada, api.ListDocumentEditsRequestObject{DocumentId: o.id})
	apitest.Answer(t, edits)
	if got := edits.(api.ListDocumentEdits200JSONResponse); err != nil || got.Version != 2 ||
		len(got.Items) != 1 || got.Items[0].Suggested || len(got.Items[0].Written) != 1 {
		t.Errorf("edits: %+v %v", got, err)
	}
	undone, err := o.handlers.UndoDocumentEdit(o.ada, api.UndoDocumentEditRequestObject{DocumentId: o.id, EditId: *suggested.EditId})
	apitest.Answer(t, undone)
	if err != nil || o.blocks()[1].Markdown != "two" {
		t.Errorf("undone: %+v %v", undone, err)
	}
}
