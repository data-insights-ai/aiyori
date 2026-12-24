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
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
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

// A taken name and a stale version are conflicts a client acts on in
// ways of their own (another name; read again), so each has its type.
func TestATakenNameAndAStaleVersionHaveTypesOfTheirOwn(t *testing.T) {
	for err, want := range map[error]api.ProblemType{
		workflows.ErrNameTaken: api.ProblemNameTaken, workflows.ErrStale: api.ProblemVersionStale,
	} {
		got, ok := Type(fmt.Errorf("x: %w", err))
		if !ok || got != want || !slices.Contains(Types, got) {
			t.Errorf("%v: %v", err, got)
		}
		status, _ := Status(err)
		if status != http.StatusConflict || got.Status != http.StatusConflict {
			t.Errorf("%v: status %d", err, status)
		}
	}
	_, ok := Type(workflows.ErrConflict)
	if ok {
		t.Error("another conflict has a type of its own")
	}
}

// The contract's enum holds every code the module answers.
func TestTheContractNamesEveryCode(t *testing.T) {
	for _, c := range definition.Codes() {
		if !api.WorkflowProblemCode(c).Valid() {
			t.Errorf("%s is not in WorkflowProblemCode", c)
		}
	}
}

// A problem of a validation carries its code and params beside its
// English message.
func TestAProblemCarriesItsCode(t *testing.T) {
	got := toProblems([]workflows.Problem{definition.NewProblem("/definition/steps/0/text", definition.CodeText, definition.Params{"max": 4000})})
	if len(got) != 1 || got[0].Code != api.WorkflowProblemCodeText || got[0].Params == nil || (*got[0].Params)["max"] != 4000 ||
		got[0].Message != "a text of 1 to 4000 characters" {
		t.Errorf("problems %+v", got)
	}
}

// The catalog lists the triggers, then the steps, each with its role.
func TestTheCatalogListsTriggersThenSteps(t *testing.T) {
	h := NewHandlers(workflows.NewService(workflows.Ports{}), nil, nil)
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
	h := NewHandlers(workflows.NewService(workflows.Ports{}), nil, nil)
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
	err = json.Unmarshal(served, &want)
	if err != nil {
		t.Fatal(err)
	}
	err = json.Unmarshal(kept, &got)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%s differs from the catalog (%v); the catalog is:\n%s", mock, err, served)
	}
}
