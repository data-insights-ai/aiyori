// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi"
)

// The caller reads their command's answer and dismisses it; another
// person's is not found, as one that is gone.
func TestACommandAnswerIsReadAndDismissedThroughTheAPI(t *testing.T) {
	caller := uuid.NewV7()
	answers := assistanttest.NewAnswers(time.Minute, time.Now)
	mine := assistant.CommandAnswer{
		ID: uuid.NewV7(), AssistantID: uuid.NewV7(), OwnerID: caller, State: chat.AnswerDone, Problem: chat.ProblemCutOff, Markdown: "**Friday**",
	}
	theirs := assistant.CommandAnswer{ID: uuid.NewV7(), OwnerID: uuid.NewV7(), State: chat.AnswerWriting}
	for _, a := range []assistant.CommandAnswer{mine, theirs} {
		if err := answers.PutAnswer(t.Context(), a); err != nil {
			t.Fatal(err)
		}
	}
	service := assistant.NewService(assistanttest.NewStore(), nil, assistanttest.TestModels, nil, assistant.WithCommandAnswers(answers))
	strict := api.NewStrictHandlerWithOptions(all{Handlers: httpapi.NewHandlers(service, httpapi.Parts{})}, nil, api.StrictHTTPServerOptions{
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			status, _ := httpapi.Status(err)
			apitest.Error(w, err, status)
		},
	})
	routes := apitest.Routes(t, strict)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := identity.WithPrincipal(r.Context(), identity.Principal{UserID: caller, Role: identity.RoleMember, SessionID: uuid.NewV7()})
		routes.ServeHTTP(w, r.WithContext(ctx))
	})
	got := decode[api.CommandAnswer](t, do(t, h, http.MethodGet, "/command-answers/"+mine.ID.String(), nil), http.StatusOK)
	if got.Markdown != "**Friday**" || got.State != api.CommandAnswerStateDone || got.Problem == nil || *got.Problem != api.CommandProblemCutOff ||
		uuid.UUID(got.AssistantId) != mine.AssistantID {
		t.Errorf("read %+v", got)
	}
	if rec := do(t, h, http.MethodGet, "/command-answers/"+theirs.ID.String(), nil); rec.Code != http.StatusNotFound {
		t.Errorf("another's: %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, "/command-answers/"+mine.ID.String(), nil); rec.Code != http.StatusNoContent {
		t.Errorf("dismiss: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, h, http.MethodGet, "/command-answers/"+mine.ID.String(), nil); rec.Code != http.StatusNotFound {
		t.Errorf("after dismissing: %d", rec.Code)
	}
}

// serveAs is the service's operations, called by caller in a session.
func serveAs(t *testing.T, service *assistant.Service, caller uuid.UUID) http.Handler {
	t.Helper()
	return serveHandlers(t, httpapi.NewHandlers(service, httpapi.Parts{}), caller)
}

// serveHandlers is the operations of h, called by caller in a session.
func serveHandlers(t *testing.T, h *httpapi.Handlers, caller uuid.UUID) http.Handler {
	t.Helper()
	strict := api.NewStrictHandlerWithOptions(all{Handlers: h}, nil, api.StrictHTTPServerOptions{
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			status, _ := httpapi.Status(err)
			apitest.Error(w, err, status)
		},
	})
	routes := apitest.Routes(t, strict)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := identity.WithPrincipal(r.Context(), identity.Principal{UserID: caller, Role: identity.RoleMember, SessionID: uuid.NewV7()})
		routes.ServeHTTP(w, r.WithContext(ctx))
	})
}
