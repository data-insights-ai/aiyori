// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/internal/httpapi"
)

// all answers the connector operations; any other is not served here.
type all struct {
	*httpapi.Handlers
	others
}

type others struct{ api.StrictServerInterface }

type admins []uuid.UUID

func (a admins) AdminIDs(context.Context) ([]uuid.UUID, error) { return a, nil }

// newServerOn serves the connector operations to an admin in a browser
// session, on in-memory ports whose servers are remote.
func newServerOn(t *testing.T, remote *connectorstest.Remote) http.Handler {
	t.Helper()
	admin := uuid.NewV7()
	public := &url.URL{Scheme: "https", Host: "chat.example"}
	service := connectors.NewService(connectors.Ports{
		Store: connectorstest.NewConnectors(), Sealer: connectorstest.Sealer{}, Remote: remote, States: oauth2.NewMemoryStateStore(),
		TokenClient: remote.TokenClient(), Scopes: connectorstest.Scopes{}, Admins: admins{admin}, Audit: &audittest.Recorder{}, PublicURL: public,
	})
	problem := func(w http.ResponseWriter, _ *http.Request, err error) {
		status, ok := httpapi.Status(err)
		if !ok {
			status = http.StatusInternalServerError
		}
		apitest.Error(w, err, status)
	}
	strict := api.NewStrictHandlerWithOptions(all{Handlers: httpapi.NewHandlers(service)}, nil,
		api.StrictHTTPServerOptions{ResponseErrorHandlerFunc: problem, RequestErrorHandlerFunc: problem})
	routes := apitest.Routes(t, strict)
	session := uuid.NewV7()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := identity.WithPrincipal(r.Context(), identity.Principal{UserID: admin, Role: identity.RoleAdmin, SessionID: session})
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

// The module's errors map to their status; the ones naming a field or
// what is taken reach the client.
func TestTheModulesErrorsMapToTheirStatus(t *testing.T) {
	for err, want := range map[error]int{
		connectors.ErrNotFound: http.StatusNotFound, connectors.ErrForbidden: http.StatusForbidden,
		connectors.ErrInvalidInput: http.StatusUnprocessableEntity, connectors.ErrConflict: http.StatusConflict,
	} {
		detail := want == http.StatusUnprocessableEntity || want == http.StatusConflict
		if got, ok := httpapi.Status(err); !ok || got != want || detail != httpapi.Detail(err) {
			t.Errorf("%v: %d", err, got)
		}
	}
}
