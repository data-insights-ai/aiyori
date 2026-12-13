// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
)

func TestTheSearchModelThroughTheAPI(t *testing.T) {
	h := newServer(t)
	models := decode[api.AssistantModelList](t, do(t, h, http.MethodGet, "/assistant-models?purpose=search", nil), http.StatusOK)
	if len(models.Items) != 1 || models.Items[0].Id != "test-embed" || !models.Items[0].Keyed {
		t.Fatalf("embedding models %+v", models)
	}
	if got := decode[api.AiSearch](t, do(t, h, http.MethodGet, "/ai-search", nil), http.StatusOK); got.Model != nil {
		t.Errorf("a new organization's search %+v", got)
	}
	on := api.AiSearch{Model: &api.AiSearchModel{Provider: "anthropic", Id: "test-embed"}}
	if got := decode[api.AiSearch](t, do(t, h, http.MethodPut, "/ai-search", on), http.StatusOK); got.Model == nil || *got.Model != *on.Model {
		t.Errorf("set %+v", got)
	}
	chat := api.AiSearch{Model: &api.AiSearchModel{Provider: "anthropic", Id: "claude-sonnet-5-5"}}
	if rec := do(t, h, http.MethodPut, "/ai-search", chat); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a chat model as the search model: %d %s", rec.Code, rec.Body)
	}
	if got := decode[api.AiSearch](t, do(t, h, http.MethodPut, "/ai-search", api.AiSearch{}), http.StatusOK); got.Model != nil {
		t.Errorf("turned off %+v", got)
	}
}
