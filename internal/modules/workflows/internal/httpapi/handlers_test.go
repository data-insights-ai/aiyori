// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// Each error of the module has its status; a definition's problems say
// where they are.
func TestTheErrorsMapToTheirStatus(t *testing.T) {
	invalid := &workflows.Invalid{Problems: []workflows.Problem{{Path: "/definition/steps/0/text", Message: "is needed"}}}
	for err, want := range map[error]int{
		workflows.ErrNotFound: http.StatusNotFound, workflows.ErrForbidden: http.StatusForbidden,
		workflows.ErrInvalidInput: http.StatusUnprocessableEntity, workflows.ErrConflict: http.StatusConflict,
		invalid: http.StatusUnprocessableEntity,
	} {
		if got, ok := Status(fmt.Errorf("x: %w", err)); !ok || got != want {
			t.Errorf("%v: %d", err, got)
		}
	}
	if _, ok := Status(errors.New("other")); ok {
		t.Error("an error of another mapped")
	}
	if !Detail(invalid) || Detail(workflows.ErrNotFound) {
		t.Error("detail")
	}
}

// The catalog lists the triggers, then the steps, each with its role.
func TestTheCatalogListsTriggersThenSteps(t *testing.T) {
	h := NewHandlers(workflows.NewService(workflows.Ports{}), nil)
	answer, err := h.ListWorkflowKinds(t.Context(), api.ListWorkflowKindsRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, answer)
	items := answer.(api.ListWorkflowKinds200JSONResponse).Items
	if len(items) < 2 || items[0].Role != api.WorkflowKindRoleTrigger || items[len(items)-1].Role != api.WorkflowKindRoleStep {
		t.Errorf("catalog: %+v", items)
	}
}

// The web app's mock serves the catalog as the server does, so the editor
// and its tests build their forms from the real kinds; a changed kind
// changes the mock's copy with it.
func TestTheWebMockServesTheCatalog(t *testing.T) {
	h := NewHandlers(workflows.NewService(workflows.Ports{}), nil)
	answer, err := h.ListWorkflowKinds(t.Context(), api.ListWorkflowKindsRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	apitest.Answer(t, answer)
	served, err := json.Marshal(answer.(api.ListWorkflowKinds200JSONResponse).Items, jsontext.WithIndent("  "))
	if err != nil {
		t.Fatal(err)
	}
	const mock = "../../../../../web/src/features/workflows/mocks/kinds.json"
	kept, err := os.ReadFile(mock)
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	if err := json.Unmarshal(served, &want); err != nil {
		t.Fatal(err)
	}
	err = json.Unmarshal(kept, &got)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%s differs from the catalog (%v); the catalog is:\n%s", mock, err, served)
	}
}
