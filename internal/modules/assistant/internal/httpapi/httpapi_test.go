// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/docs"
	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/assistanttest"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/feedback"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/handbook"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/hooks"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/skills"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
)

// all is a full server from this module's handlers; the rest is a nil
// interface one level deeper, as in the other modules' adapter tests.
type all struct {
	*httpapi.Handlers
	// ProposalsAPI answers listProposals and the decisions, as notify
	// does in the api; nil where a test needs none.
	*notifytest.ProposalsAPI
	others
}

type others struct{ api.StrictServerInterface }

// newServer serves the assistant operations to an admin in a session.
func newServer(t *testing.T) http.Handler {
	t.Helper()
	accounts := identitytest.NewStore()
	admin := identity.User{ID: uuid.NewV7(), Kind: identity.KindPerson, DisplayName: "Ada", Role: identity.RoleAdmin, Handle: make([]byte, 32)}
	if err := accounts.InsertUser(t.Context(), admin); err != nil {
		t.Fatal(err)
	}
	identities, err := identity.NewService(accounts, identitytest.NewCeremonies(), &identitytest.Authenticator{},
		identity.Settings{
			PublicURL: &url.URL{Scheme: "https", Host: "chat.example"}, Scopes: []string{identity.ScopeIdentityAdminRead, identity.ScopeIdentityAdminWrite},
			Limits: identitytest.Limits,
		})
	if err != nil {
		t.Fatal(err)
	}
	people := module.NewAccounts(identities, module.IdentityParts{
		ServiceAccounts: serviceaccounts.New(identities, accounts), People: people.New(identities, accounts),
	})
	// A fixed clock: usage without a month is this one's.
	month := func() time.Time { return time.Date(2031, 3, 9, 0, 0, 0, 0, time.UTC) }
	bills, _ := assistanttest.NewBilling(assistanttest.NewRuns(), nil, month, assistanttest.Fallback)
	store, runs := assistanttest.NewStore(), assistanttest.NewRuns()
	service := assistant.NewService(store, people, assistanttest.TestModels, bills)
	ratings := feedback.NewService(feedback.Ports{
		Store: assistanttest.NewFeedback(runs, store), Assistants: service, Messages: noMessages{}, People: people,
		Models: assistanttest.TestModels, Queue: &assistanttest.Evaluations{}, EvaluationsPerHour: 1,
	})
	guide, err := handbook.NewService(docs.Handbook)
	if err != nil {
		t.Fatal(err)
	}
	problem := func(w http.ResponseWriter, _ *http.Request, err error) {
		status, ok := httpapi.Status(err)
		if errors.Is(err, identity.ErrInvalidInput) {
			status, ok = http.StatusUnprocessableEntity, true
		}
		if !ok {
			status = http.StatusInternalServerError
		}
		apitest.Error(w, err, status)
	}
	scopes := skills.NewService(skills.Ports{Store: assistanttest.NewSkills(), Assistants: service})
	rules := hooks.NewService(hooks.Ports{Store: assistanttest.NewHooks(), Assistants: service, Audit: &audittest.Recorder{}})
	parts := httpapi.Parts{Billing: bills, Skills: scopes, Hooks: rules, Feedback: ratings, Handbook: guide}
	strict := api.NewStrictHandlerWithOptions(all{Handlers: httpapi.NewHandlers(service, parts)}, nil,
		api.StrictHTTPServerOptions{ResponseErrorHandlerFunc: problem, RequestErrorHandlerFunc: problem})
	routes := apitest.Routes(t, strict)
	session := uuid.NewV7()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := identity.WithPrincipal(r.Context(), identity.Principal{UserID: admin.ID, Role: identity.RoleAdmin, SessionID: session})
		routes.ServeHTTP(w, r.WithContext(ctx))
	})
}

func do(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequestWithContext(t.Context(), method, "/api/v1"+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder, status int) T {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, want %d: %s", rec.Code, status, rec.Body)
	}
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAnAssistantIsCreatedChangedAndDisabledThroughTheAPI(t *testing.T) {
	h := newServer(t)
	models := decode[api.AssistantModelList](t, do(t, h, http.MethodGet, "/assistant-models", nil), http.StatusOK)
	if len(models.Items) != 4 || !models.Items[0].Keyed || !models.Items[0].Priced || models.Items[3].Keyed {
		t.Fatalf("models %+v: the configured anthropic key, no openai key", models)
	}
	created := decode[api.Assistant](t, do(t, h, http.MethodPost, "/assistants", api.AssistantRequest{
		DisplayName: "Release Helper", Owner: api.AssistantOwnerOrganization, Provider: "anthropic", Model: models.Items[0].Id,
		Instructions: new("Answer in English."),
	}), http.StatusCreated)
	if created.Initials != "RH" || created.OwnerId != nil || created.Instructions != "Answer in English." {
		t.Fatalf("created %+v", created)
	}
	path := "/assistants/" + created.Id.String()
	changed := decode[api.Assistant](t, do(t, h, http.MethodPatch, path, api.AssistantChange{Initials: new("rh"), Model: new(models.Items[1].Id)}), http.StatusOK)
	if changed.Initials != "RH" || changed.Model != models.Items[1].Id {
		t.Errorf("changed %+v", changed)
	}
	if got := decode[api.Assistant](t, do(t, h, http.MethodPost, path+"/disable", nil), http.StatusOK); !got.Disabled {
		t.Errorf("disable %+v", got)
	}
	if got := decode[api.Assistant](t, do(t, h, http.MethodPost, path+"/enable", nil), http.StatusOK); got.Disabled {
		t.Errorf("enable %+v", got)
	}
	list := decode[api.AssistantList](t, do(t, h, http.MethodGet, "/assistants", nil), http.StatusOK)
	if len(list.Items) != 1 || list.Items[0].Id != created.Id {
		t.Errorf("list %+v", list)
	}
	if rec := do(t, h, http.MethodGet, "/assistants/"+uuid.NewV7().String(), nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown: %d", rec.Code)
	}
	rec := do(t, h, http.MethodPost, "/assistants", api.AssistantRequest{
		DisplayName: "x", Owner: api.AssistantOwnerOrganization, Provider: "openai", Model: models.Items[0].Id,
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a model of another provider: %d %s", rec.Code, rec.Body)
	}
}

func TestAKeyNeverLeavesTheAPI(t *testing.T) {
	h := newServer(t)
	const secret = "placeholder-for-a-key-abcd"
	rec := do(t, h, http.MethodPost, "/ai-providers", api.AiProviderRequest{
		Scope: api.AiProviderScopeOrganization, Provider: "anthropic", Key: new(secret), MonthlyLimitUsd: new(25.5), PersonLimitUsd: new(5.0),
	})
	created := decode[api.AiProvider](t, rec, http.StatusCreated)
	if created.Last4 != "abcd" || *created.MonthlyLimitUsd != 25.5 || *created.PersonLimitUsd != 5 || created.OwnerId != nil {
		t.Errorf("created %+v", created)
	}
	path := "/ai-providers/" + created.Id.String()
	replaced := decode[api.AiProvider](t, do(t, h, http.MethodPut, path+"/secret", api.AiProviderSecret{Key: new(secret + "wxyz")}), http.StatusOK)
	limited := decode[api.AiProvider](t, do(t, h, http.MethodPut, path+"/limits", api.AiProviderLimits{MonthlyLimitUsd: new(10.0)}), http.StatusOK)
	if replaced.Last4 != "wxyz" || limited.PersonLimitUsd != nil || *limited.MonthlyLimitUsd != 10 {
		t.Errorf("replaced %+v, limited %+v", replaced, limited)
	}
	list := do(t, h, http.MethodGet, "/ai-providers?scope=organization", nil)
	for _, body := range []string{rec.Body.String(), list.Body.String()} {
		if strings.Contains(body, secret[:12]) {
			t.Errorf("a response holds the key: %s", body)
		}
	}
	if got := decode[api.AiProviderList](t, list, http.StatusOK); len(got.Items) != 1 {
		t.Errorf("list %+v", got)
	}
	rec = do(t, h, http.MethodPost, "/ai-providers", api.AiProviderRequest{Scope: api.AiProviderScopeOrganization, Provider: "anthropic", Key: new(secret)})
	if rec.Code != http.StatusConflict {
		t.Errorf("a second anthropic key: %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, path, nil); rec.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", rec.Code, rec.Body)
	}
}

// The organization's instructions round-trip, trimmed, and one too long
// is refused.
func TestTheOrganizationsInstructionsThroughTheAPI(t *testing.T) {
	h := newServer(t)
	if got := decode[api.AssistantInstructions](t, do(t, h, http.MethodGet, "/assistant-instructions", nil), http.StatusOK); got.Instructions != "" {
		t.Errorf("none at first: %+v", got)
	}
	set := do(t, h, http.MethodPut, "/assistant-instructions", api.AssistantInstructions{Instructions: " Never name a customer. "})
	got := decode[api.AssistantInstructions](t, set, http.StatusOK)
	if got.Instructions != "Never name a customer." {
		t.Errorf("set %+v", got)
	}
	got = decode[api.AssistantInstructions](t, do(t, h, http.MethodGet, "/assistant-instructions", nil), http.StatusOK)
	if got.Instructions != "Never name a customer." {
		t.Errorf("read %+v", got)
	}
	if rec := do(t, h, http.MethodPut, "/assistant-instructions", api.AssistantInstructions{Instructions: strings.Repeat("a", 20001)}); rec.Code/100 != 4 {
		t.Errorf("too long: %d", rec.Code)
	}
}

func TestThePolicyPersonLimitsAndUsageThroughTheAPI(t *testing.T) {
	h := newServer(t)
	if got := decode[api.AiBilling](t, do(t, h, http.MethodGet, "/ai-billing", nil), http.StatusOK); got.Policy != api.AiBillingPolicyOrganization {
		t.Errorf("default policy %+v", got)
	}
	got := decode[api.AiBilling](t, do(t, h, http.MethodPut, "/ai-billing", api.AiBilling{Policy: api.AiBillingPolicyMixed}), http.StatusOK)
	if got.Policy != api.AiBillingPolicyMixed {
		t.Errorf("set policy %+v", got)
	}
	person := uuid.NewV7().String()
	limit := decode[api.AiPersonLimit](t, do(t, h, http.MethodPut, "/ai-person-limits/"+person, api.AiPersonLimitRequest{MonthlyLimitUsd: 3}), http.StatusOK)
	if limit.MonthlyLimitUsd != 3 {
		t.Errorf("person limit %+v", limit)
	}
	if got := decode[api.AiPersonLimitList](t, do(t, h, http.MethodGet, "/ai-person-limits", nil), http.StatusOK); len(got.Items) != 1 {
		t.Errorf("person limits %+v", got)
	}
	if rec := do(t, h, http.MethodDelete, "/ai-person-limits/"+person, nil); rec.Code != http.StatusNoContent {
		t.Errorf("delete person limit: %d", rec.Code)
	}
	usage := decode[api.AiUsage](t, do(t, h, http.MethodGet, "/ai-usage?by=model&month=2026-11", nil), http.StatusOK)
	if usage.Month != "2026-11" || len(usage.Items) != 0 {
		t.Errorf("usage %+v", usage)
	}
	if got := decode[api.AiUsage](t, do(t, h, http.MethodGet, "/ai-usage?by=model", nil), http.StatusOK); got.Month != "2031-03" {
		t.Errorf("usage without a month is of %s, not the service clock's", got.Month)
	}
	if rec := do(t, h, http.MethodGet, "/ai-usage?by=model&month=2026-13", nil); rec.Code == http.StatusOK {
		t.Error("a month that does not exist")
	}
}
