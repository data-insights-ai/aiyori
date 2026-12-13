// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"testing"

	"github.com/oapi-codegen/runtime/types"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/draftstest"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/internal/httpapi"
)

// A draft is saved, listed with its snippet, read whole by its place and
// cleared by an empty text; a thread without its channel is refused.
func TestTheDraftOperations(t *testing.T) {
	h := draftstest.NewHarness(t)
	handlers := httpapi.NewHandlers(h.Service)
	ada, _ := h.Person()
	c := h.Channel(ada, "general")
	root := h.Post(ada, c.ID, "hi")
	channel := types.UUID(c.ID)
	saved, err := handlers.SaveDraft(ada, api.SaveDraftRequestObject{Body: &api.SaveDraftJSONRequestBody{ChannelId: channel, Markdown: "hel"}})
	apitest.Answer(t, saved)
	if err != nil || *saved.(api.SaveDraft200JSONResponse).Markdown != "hel" {
		t.Fatalf("save: %+v, %v", saved, err)
	}
	list, err := handlers.ListDrafts(ada, api.ListDraftsRequestObject{})
	apitest.Answer(t, list)
	if items := list.(api.ListDrafts200JSONResponse).Items; err != nil || len(items) != 1 || items[0].Markdown != nil || items[0].Snippet != "hel" {
		t.Errorf("list: %+v, %v", list, err)
	}
	at, err := handlers.ListDrafts(ada, api.ListDraftsRequestObject{Params: api.ListDraftsParams{ChannelId: &channel}})
	apitest.Answer(t, at)
	if items := at.(api.ListDrafts200JSONResponse).Items; err != nil || len(items) != 1 || *items[0].Markdown != "hel" {
		t.Errorf("the draft of the channel: %+v, %v", at, err)
	}
	thread := types.UUID(root.ID)
	listDrafts, err := handlers.ListDrafts(ada, api.ListDraftsRequestObject{Params: api.ListDraftsParams{ThreadRootId: &thread}})
	apitest.Answer(t, listDrafts)
	if statusOf(err) != http.StatusUnprocessableEntity {
		t.Errorf("a thread without its channel: %v", err)
	}
	res, err := handlers.SaveDraft(ada, api.SaveDraftRequestObject{Body: &api.SaveDraftJSONRequestBody{ChannelId: channel, Markdown: ""}})
	apitest.Answer(t, res)
	if err != nil {
		t.Errorf("clear: %+v, %v", res, err)
	} else if _, ok := res.(api.SaveDraft204Response); !ok {
		t.Errorf("clear answers %T", res)
	}
}

func statusOf(err error) int {
	status, _ := httpapi.Status(err)
	return status
}

// The errors that name a field, a limit or a scope reach the client.
func TestTheModulesErrorsMapToTheirStatus(t *testing.T) {
	for err, want := range map[error]int{
		drafts.ErrNotFound: http.StatusNotFound, drafts.ErrForbidden: http.StatusForbidden,
		drafts.ErrInvalidInput: http.StatusUnprocessableEntity, drafts.ErrConflict: http.StatusConflict,
	} {
		if got, ok := httpapi.Status(err); !ok || got != want || (want != http.StatusNotFound) != httpapi.Detail(err) {
			t.Errorf("%v: %d", err, got)
		}
	}
}
