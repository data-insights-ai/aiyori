// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// noMessages lets nobody read an answer in chat.
type noMessages struct{}

func (noMessages) Message(context.Context, uuid.UUID) (chat.MessageView, error) {
	return chat.MessageView{}, chat.ErrNotFound
}

func TestVersionsAndEvaluationsThroughTheAPI(t *testing.T) {
	h, handlers := newHandlers(t)
	ctx := identity.WithPrincipal(t.Context(), asAdmin)
	created, err := handlers.CreateHosted(ctx, "Desk", api.AgentOwnerOrganization, api.HostedAgentSettings{
		Provider: "anthropic", Model: "claude-sonnet-5-5", Instructions: new("Be brief."),
	})
	if err != nil {
		t.Fatal(err)
	}
	path := "/agents/" + created.Id.String()
	if _, err := handlers.ChangeHosted(ctx, uuid.UUID(created.Id), api.AssistantChange{Instructions: new("Be kind.")}); err != nil {
		t.Fatal(err)
	}
	versions := decode[api.AssistantVersionList](t, do(t, h, http.MethodGet, path+"/versions", nil), http.StatusOK)
	if len(versions.Items) != 2 || !versions.Items[0].Current || versions.Items[1].Instructions != "Be brief." {
		t.Fatalf("versions %+v", versions)
	}
	set := decode[api.EvaluationSet](t, do(t, h, http.MethodPost, path+"/evaluation-sets", api.EvaluationSetRequest{
		Name: "Support", Questions: []string{"How do I reset my password?"},
	}), http.StatusCreated)
	set = decode[api.EvaluationSet](t, do(t, h, http.MethodPut, path+"/evaluation-sets/"+set.Id.String(), api.EvaluationSetRequest{
		Name: "Support", Questions: []string{"a", "b"},
	}), http.StatusOK)
	if sets := decode[api.EvaluationSetList](t, do(t, h, http.MethodGet, path+"/evaluation-sets", nil), http.StatusOK); len(sets.Items) != 1 {
		t.Errorf("sets %+v", sets)
	}
	e := decode[api.Evaluation](t, do(t, h, http.MethodPost, path+"/evaluations", api.EvaluationRequest{SetId: set.Id, Sides: []api.EvaluationSideRequest{
		{Version: new(1)}, {Candidate: &api.EvaluationCandidate{Provider: "anthropic", Model: "claude-haiku-5", Instructions: "Be terse."}},
	}}), http.StatusAccepted)
	if e.State != api.EvaluationStateRunning || len(e.Sides) != 2 || *e.Sides[0].Version != 1 || e.Sides[1].Version != nil || len(e.Questions) != 2 {
		t.Errorf("evaluation %+v", e)
	}
	got := decode[api.Evaluation](t, do(t, h, http.MethodGet, path+"/evaluations/"+e.Id.String(), nil), http.StatusOK)
	if got.Id != e.Id || len(got.Answers) != 0 {
		t.Errorf("got %+v", got)
	}
	if list := decode[api.EvaluationList](t, do(t, h, http.MethodGet, path+"/evaluations", nil), http.StatusOK); len(list.Items) != 1 {
		t.Errorf("list %+v", list)
	}
	second := api.EvaluationRequest{SetId: set.Id, Sides: []api.EvaluationSideRequest{{Version: new(1)}, {Version: new(2)}}}
	if rec := do(t, h, http.MethodPost, path+"/evaluations", second); rec.Code != http.StatusConflict {
		t.Errorf("a second while one runs: %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, path+"/evaluations/"+e.Id.String(), nil); rec.Code != http.StatusConflict {
		t.Errorf("deleting a running one: %d", rec.Code)
	}
	rec := do(t, h, http.MethodPost, path+"/evaluations", api.EvaluationRequest{SetId: set.Id, Sides: []api.EvaluationSideRequest{{Version: new(1)}}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("one side: %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, path+"/evaluation-sets/"+set.Id.String(), nil); rec.Code != http.StatusNoContent {
		t.Errorf("delete the set: %d", rec.Code)
	}
}

// Past the hourly limit of evaluations a start answers 429, whichever
// assistant it compares.
func TestEvaluationsPastTheHourlyLimitAnswer429(t *testing.T) {
	h, handlers := newHandlers(t)
	ctx := identity.WithPrincipal(t.Context(), asAdmin)
	for i, want := range []int{http.StatusAccepted, http.StatusTooManyRequests} {
		created, err := handlers.CreateHosted(ctx, fmt.Sprintf("Desk %d", i), api.AgentOwnerOrganization, api.HostedAgentSettings{
			Provider: "anthropic", Model: "claude-sonnet-5-5",
		})
		if err != nil {
			t.Fatal(err)
		}
		path := "/agents/" + created.Id.String()
		set := decode[api.EvaluationSet](t, do(t, h, http.MethodPost, path+"/evaluation-sets", api.EvaluationSetRequest{
			Name: "Support", Questions: []string{"a"},
		}), http.StatusCreated)
		in := api.EvaluationRequest{SetId: set.Id, Sides: []api.EvaluationSideRequest{{Version: new(1)}, {Version: new(1)}}}
		if rec := do(t, h, http.MethodPost, path+"/evaluations", in); rec.Code != want {
			t.Errorf("evaluation %d: %d, want %d", i, rec.Code, want)
		}
	}
}

func TestAnAnswerNobodyMayReadIsNotRated(t *testing.T) {
	h := newServer(t)
	if rec := do(t, h, http.MethodPut, "/answers/"+uuid.NewV7().String()+"/rating", api.AnswerRatingRequest{Helpful: true}); rec.Code != http.StatusNotFound {
		t.Errorf("rate: %d", rec.Code)
	}
	others := "/answer-ratings?answerId=" + uuid.NewV7().String() + "&answerId=" + uuid.NewV7().String()
	list := decode[api.AnswerRatingList](t, do(t, h, http.MethodGet, others, nil), http.StatusOK)
	if len(list.Items) != 0 {
		t.Errorf("mine %+v", list)
	}
	if rec := do(t, h, http.MethodGet, "/answer-ratings", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("no answer named: %d", rec.Code)
	}
}

// managedElsewhere manages one agent of the other runtime.
type managedElsewhere struct{ id uuid.UUID }

func (m managedElsewhere) WrongRuntime(_ context.Context, id uuid.UUID, _ identity.Runtime) error {
	if id == m.id {
		return identity.ErrWrongRuntime
	}
	return nil
}

// An external agent's versions, evaluation sets and evaluations answer
// wrongRuntime to whoever manages it, and not found for every other id,
// as before (ADR 0040).
func TestVersionsAndEvaluationsOfTheOtherRuntimeAnswerWrongRuntime(t *testing.T) {
	outside := uuid.NewV7()
	h, _ := newHandlers(t, managedElsewhere{outside})
	for _, sub := range []string{"/versions", "/evaluation-sets", "/evaluations"} {
		if rec := do(t, h, http.MethodGet, "/agents/"+outside.String()+sub, nil); rec.Code != http.StatusConflict {
			t.Errorf("%s of the manager's: %d %s", sub, rec.Code, rec.Body)
		}
		if rec := do(t, h, http.MethodGet, "/agents/"+uuid.NewV7().String()+sub, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s of any other id: %d", sub, rec.Code)
		}
	}
}
