// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/httpx/v2/middleware/requestid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// scimWorld is the api with a sign-on provider whose provisioning is
// connected, and an admin with a key of their own.
type scimWorld struct {
	app               testApp
	token, adminToken string
}

func newSCIMWorld(t *testing.T) scimWorld {
	t.Helper()
	accounts := identitytest.NewStore()
	w := scimWorld{app: newTestApp(t, accounts, "dev")}
	ada := uuid.NewV7()
	if err := accounts.InsertUser(t.Context(), identity.User{ID: ada, Kind: identity.KindPerson, Email: "ada@example.org",
		DisplayName: "Ada", Role: identity.RoleAdmin, Handle: []byte{1}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	provider := signon.SignOnProvider{
		ID: uuid.NewV7(), Name: "Entra", Kind: signon.KindOIDC,
		Issuer: "https://login.example/t/v2.0", ClientID: "aiyori", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := accounts.InsertSignOnProvider(t.Context(), provider); err != nil {
		t.Fatal(err)
	}
	session := identity.WithPrincipal(t.Context(), identity.Principal{UserID: ada, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	c, err := w.app.parts.Provisioning.Connect(session, provider.ID)
	if err != nil {
		t.Fatal(err)
	}
	scimKey := identity.NewAPIKey{
		Name: "mine", Scopes: []string{identity.ScopeScimRead, identity.ScopeScimWrite, identity.ScopeScimAdminRead, identity.ScopeScimAdminWrite},
	}
	mine, err := w.app.parts.Keys.CreateMyAPIKey(session, scimKey)
	if err != nil {
		t.Fatal(err)
	}
	w.token, w.adminToken = c.Token, mine.Token
	return w
}

func (w scimWorld) do(t *testing.T, token string) func(method, path string, body []byte) (int, []byte) {
	return func(method, path string, body []byte) (int, []byte) {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), method, "/api/v1/scim/v2"+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/scim+json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		requestid.WithRequestID(w.app.handler).ServeHTTP(rec, req)
		out, _ := io.ReadAll(rec.Body)
		return rec.Code, out
	}
}

// The api mounts the endpoint behind the key's authentication: the
// connection's key reaches it, an admin's key of every scope gets 403,
// no key or a wrong one 401. The recorded sequences replay in the
// module's endpoint_test.go.
func TestTheSCIMEndpointTakesOnlyTheConnectionsKey(t *testing.T) {
	w := newSCIMWorld(t)
	if status, body := w.do(t, w.token)(http.MethodGet, "/Users", nil); status != http.StatusOK {
		t.Fatalf("the connection's key: %d %s", status, body)
	}
	if status, body := w.do(t, w.adminToken)(http.MethodGet, "/Users", nil); status != http.StatusForbidden {
		t.Fatalf("an admin's key of all scopes: %d %s", status, body)
	}
	if status, _ := w.do(t, "")(http.MethodGet, "/Users", nil); status != http.StatusUnauthorized {
		t.Fatalf("no key: %d", status)
	}
	if status, _ := w.do(t, "aiyori_bogus")(http.MethodGet, "/Users", nil); status != http.StatusUnauthorized {
		t.Fatalf("a wrong key: %d", status)
	}
}
