// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"uuid"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/httpapi"
)

func typing(text string) []api.DocumentStep {
	return []api.DocumentStep{{
		"stepType": "replace", "from": 1, "to": 1,
		"slice": map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}},
	}}
}

// A document through its operations: created, written in, read as the
// editor's tree and as Markdown, caught up with in pages, renamed, listed
// and deleted.
func TestTheDocumentOperations(t *testing.T) {
	h := documentstest.NewHarness(t)
	handlers := httpapi.NewHandlers(h.Service)
	ada, _ := h.Member()
	channel := types.UUID(h.Channel(ada, "plans", chat.KindPrivate).ID)
	created, err := handlers.CreateDocument(ada, api.CreateDocumentRequestObject{ChannelId: channel, Body: &api.NewDocument{Title: "Plan"}})
	apitest.Answer(t, created)
	if err != nil {
		t.Fatal(err)
	}
	d := created.(api.CreateDocument201JSONResponse)
	if d.Content == nil || (*d.Content)["type"] != "doc" || d.Markdown != nil || d.Schema != documents.SchemaVersion {
		t.Errorf("created: %+v", d)
	}
	for v, text := range []string{"world", "hello "} {
		sent, err := handlers.SendDocumentCommit(ada, api.SendDocumentCommitRequestObject{DocumentId: d.Id, Body: &api.NewDocumentCommit{
			Version: v, Ref: types.UUID(uuid.NewV7()), Schema: d.Schema, Steps: typing(text),
		}})
		apitest.Answer(t, sent)
		if err != nil || sent.(api.SendDocumentCommit200JSONResponse).Version != v+1 {
			t.Fatalf("send %d: %+v, %v", v, sent, err)
		}
	}
	markdown := api.GetDocumentParamsFormatMarkdown
	read, err := handlers.GetDocument(ada, api.GetDocumentRequestObject{DocumentId: d.Id, Params: api.GetDocumentParams{Format: &markdown}})
	apitest.Answer(t, read)
	if got := read.(api.GetDocument200JSONResponse); err != nil || got.Content != nil || *got.Markdown != "hello world" || got.Version != 2 {
		t.Errorf("as Markdown: %+v, %v", got, err)
	}
	pagesThroughTheCommits(t, handlers, h, d.Id)
	renamed, err := handlers.UpdateDocument(ada, api.UpdateDocumentRequestObject{DocumentId: d.Id, Body: &api.DocumentChange{Title: "Budget"}})
	apitest.Answer(t, renamed)
	if err != nil || renamed.(api.UpdateDocument200JSONResponse).Title != "Budget" {
		t.Errorf("rename: %+v, %v", renamed, err)
	}
	list, err := handlers.ListDocuments(ada, api.ListDocumentsRequestObject{ChannelId: channel})
	apitest.Answer(t, list)
	if items := list.(api.ListDocuments200JSONResponse).Items; err != nil || len(items) != 1 || items[0].Title != "Budget" {
		t.Errorf("list: %+v, %v", items, err)
	}
	gone, err := handlers.DeleteDocument(ada, api.DeleteDocumentRequestObject{DocumentId: d.Id})
	apitest.Answer(t, gone)
	if err != nil {
		t.Errorf("delete: %v", err)
	}
}

func pagesThroughTheCommits(t *testing.T, handlers *httpapi.Handlers, h *documentstest.Harness, id types.UUID) {
	t.Helper()
	d, err := h.Store.Document(t.Context(), uuid.UUID(id))
	if err != nil {
		t.Fatal(err)
	}
	ada := identity.WithPrincipal(t.Context(), identity.Principal{UserID: d.CreatedBy, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	one, cursor := 1, (*string)(nil)
	for v := 1; v <= 2; v++ {
		res, err := handlers.ListDocumentCommits(ada, api.ListDocumentCommitsRequestObject{
			DocumentId: id, Params: api.ListDocumentCommitsParams{After: 0, Limit: &one, Cursor: cursor},
		})
		apitest.Answer(t, res)
		if err != nil {
			t.Fatal(err)
		}
		page := res.(api.ListDocumentCommits200JSONResponse)
		if len(page.Items) != 1 || page.Items[0].Version != v || (page.NextCursor != nil) != (v == 1) {
			t.Fatalf("page %d: %+v", v, page)
		}
		cursor = page.NextCursor
	}
	bad := "x"
	refused, err := handlers.ListDocumentCommits(ada, api.ListDocumentCommitsRequestObject{DocumentId: id, Params: api.ListDocumentCommitsParams{Cursor: &bad}})
	apitest.Answer(t, refused)
	if status, _ := httpapi.Status(err); status != http.StatusUnprocessableEntity {
		t.Errorf("a cursor of another list: %v", err)
	}
}

func TestThePolicyOperations(t *testing.T) {
	h := documentstest.NewHarness(t)
	handlers := httpapi.NewHandlers(h.Service)
	admin, _ := h.Person(identity.RoleAdmin)
	got, err := handlers.GetDocumentPolicy(admin, api.GetDocumentPolicyRequestObject{})
	apitest.Answer(t, got)
	if err != nil {
		t.Fatal(err)
	}
	p := got.(api.GetDocumentPolicy200JSONResponse)
	p.Limits.Blocks = 50
	set, err := handlers.SetDocumentPolicy(admin, api.SetDocumentPolicyRequestObject{Body: &api.DocumentPolicyChange{
		Version: p.Version, Creators: api.DocumentCreatorsManagers, Limits: p.Limits,
	}})
	apitest.Answer(t, set)
	if err != nil {
		t.Fatal(err)
	}
	now := set.(api.SetDocumentPolicy200JSONResponse)
	if now.Version != 1 || now.Limits.Blocks != 50 || now.Creators != api.DocumentCreatorsManagers || now.Ceilings != p.Ceilings {
		t.Errorf("set: %+v", now)
	}
}

// Each error has its status, and the ones a client acts on in a way of
// their own their type; the others' text says which field or bound.
func TestTheModulesErrorsMapToTheirStatus(t *testing.T) {
	for err, want := range map[error]struct {
		status int
		typed  api.ProblemType
		detail bool
	}{
		documents.ErrNotFound:     {status: http.StatusNotFound},
		documents.ErrForbidden:    {status: http.StatusForbidden, detail: true},
		documents.ErrInvalidInput: {status: http.StatusUnprocessableEntity, detail: true},
		documents.ErrConflict:     {status: http.StatusConflict, detail: true},
		documents.ErrTooMany:      {status: http.StatusTooManyRequests},
		documents.ErrStale:        {status: http.StatusConflict, typed: api.ProblemVersionStale},
		documents.ErrBehind:       {status: http.StatusConflict, typed: api.ProblemDocumentBehind},
		documents.ErrOutdated:     {status: http.StatusConflict, typed: api.ProblemDocumentOutdated},
		documents.ErrNewer:        {status: http.StatusConflict, typed: api.ProblemDocumentNewer},
		documents.ErrUnsettled:    {status: http.StatusConflict, typed: api.ProblemDocumentUnsettled},
		documents.ErrStaleEpoch:   {status: http.StatusConflict, typed: api.ProblemStaleEpoch},
	} {
		wrapped := fmt.Errorf("x: %w", err)
		status, ok := httpapi.Status(wrapped)
		typed, _ := httpapi.Type(wrapped)
		if !ok || status != want.status || typed != want.typed || httpapi.Detail(wrapped) != want.detail {
			t.Errorf("%v: %d %v %v", err, status, typed, httpapi.Detail(wrapped))
		}
	}
}

// A caret without a selection is a person who left.
func TestTheCaretOperation(t *testing.T) {
	h := documentstest.NewHarness(t)
	handlers := httpapi.NewHandlers(h.Service)
	ada, _ := h.Member()
	d := h.Document(ada, h.Channel(ada, "plans", chat.KindPrivate).ID, "Plan")
	for _, body := range []string{`{"version":0,"selection":{"anchor":1,"head":2}}`, `{"version":0}`} {
		var in api.ShowDocumentCaretJSONRequestBody
		if err := json.Unmarshal([]byte(body), &in); err != nil {
			t.Fatal(err)
		}
		res, err := handlers.ShowDocumentCaret(ada, api.ShowDocumentCaretRequestObject{DocumentId: types.UUID(d.ID), Body: &in})
		apitest.Answer(t, res)
		if err != nil {
			t.Fatal(err)
		}
	}
	sent := h.Live.Sent()
	if len(sent) != 2 || !strings.Contains(sent[0].Payload, `"head":2`) || strings.Contains(sent[1].Payload, "head") {
		t.Errorf("sent %+v", sent)
	}
}

// Whoever reads a channel is told that it has no document yet; whoever
// does not is told nothing of the channel.
func TestAChannelWithoutADocumentSaysSo(t *testing.T) {
	h := documentstest.NewHarness(t)
	handlers := httpapi.NewHandlers(h.Service)
	ada, _ := h.Member()
	eve, _ := h.Member()
	channel := types.UUID(h.Channel(ada, "plans", chat.KindPrivate).ID)
	none, err := handlers.GetChannelDocument(ada, api.GetChannelDocumentRequestObject{ChannelId: channel})
	apitest.Answer(t, none)
	if err != nil || none.(api.GetChannelDocument200JSONResponse).Document != nil {
		t.Errorf("before it is opened: %+v, %v", none, err)
	}
	refused, err := handlers.GetChannelDocument(eve, api.GetChannelDocumentRequestObject{ChannelId: channel})
	apitest.Answer(t, refused)
	if !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("someone outside the channel: %v", err)
	}
	opened, err := handlers.OpenChannelDocument(ada, api.OpenChannelDocumentRequestObject{ChannelId: channel})
	apitest.Answer(t, opened)
	if err != nil {
		t.Fatal(err)
	}
	there, err := handlers.GetChannelDocument(ada, api.GetChannelDocumentRequestObject{ChannelId: channel})
	apitest.Answer(t, there)
	got := there.(api.GetChannelDocument200JSONResponse).Document
	if err != nil || got == nil || got.Id != opened.(api.OpenChannelDocument200JSONResponse).Id {
		t.Errorf("once it is opened: %+v, %v", got, err)
	}
}
