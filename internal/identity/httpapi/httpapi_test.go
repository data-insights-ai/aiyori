// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/api/apitest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/externalagents"
	"github.com/data-insights-ai/aiyori/internal/identity/httpapi"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
	"github.com/data-insights-ai/aiyori/internal/identity/passkeys"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

const origin = "https://chat.example"

// all completes the interface with the operations of other tags.
// all is a full server from this module's handlers. Other modules'
// operations come from the nil interface one level deeper, so the
// shallower handlers win and a call to another module would panic, which
// no test here makes.
type all struct {
	*httpapi.Handlers
	others
}

type others struct{ api.StrictServerInterface }

func (all) GetHealth(context.Context, api.GetHealthRequestObject) (api.GetHealthResponseObject, error) {
	return api.GetHealth200JSONResponse{Status: api.HealthStatusOk, Version: "test"}, nil
}

type client struct {
	t       *testing.T
	handler http.Handler
	cookie  *http.Cookie
	// bearer, when set, is sent instead of the cookie, without an Origin.
	bearer string
	// invitations lets a test invite as the operator does.
	invitations *invitations.Service
	// store is the fake behind the handler, for what no operation makes.
	store *identitytest.Store
}

func newClient(t *testing.T, opts ...identity.Option) (*client, *identity.Service) {
	t.Helper()
	return newClientWith(t, nil, opts...)
}

// newClientWith is newClient whose single sign-on has signOn's flows.
func newClientWith(t *testing.T, signOn []signon.Option, opts ...identity.Option) (*client, *identity.Service) {
	t.Helper()
	store := identitytest.NewStore()
	scopes, err := httpapi.LoadScopes()
	if err != nil {
		t.Fatal(err)
	}
	config := identity.Settings{
		PublicURL: &url.URL{Scheme: "https", Host: "chat.example"}, Scopes: scopes.Names(), ScopeRoles: scopes.Roles(), Limits: identitytest.Limits,
	}
	service, err := identity.NewService(store, identitytest.NewCeremonies(), &identitytest.Authenticator{}, config, opts...)
	if err != nil {
		t.Fatal(err)
	}
	problem := func(w http.ResponseWriter, _ *http.Request, err error) {
		status, ok := httpapi.Status(err)
		if !ok {
			status = http.StatusInternalServerError
		}
		apitest.Error(w, err, status)
	}
	parts := httpapi.Parts{
		SignOn: signon.New(service, store, signOn...), Pictures: pictures.New(service, store), ServiceAccounts: externalagents.New(service, store),
		People: people.New(service, store), Records: records.New(service, store), Accounts: accounts.New(service, store),
		Invitations: invitations.New(service, store), Sessions: sessions.New(service, store), Keys: keys.New(service, store),
		Settings: settings.New(service, store), Passkeys: passkeys.New(service, store),
	}
	strict := api.NewStrictHandlerWithOptions(all{Handlers: httpapi.NewHandlers(service, parts, scopes, slog.New(slog.DiscardHandler))},
		[]api.StrictMiddlewareFunc{scopes.Middleware(), httpapi.Exchange()}, api.StrictHTTPServerOptions{ResponseErrorHandlerFunc: problem})
	handler := httpapi.Authenticate(service, origin, problem)(apitest.Routes(t, strict))
	return &client{t: t, handler: handler, invitations: parts.Invitations, store: store}, service
}

func (c *client) do(method, path string, body any) *httptest.ResponseRecorder {
	c.t.Helper()
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			c.t.Fatal(err)
		}
	}
	req := httptest.NewRequestWithContext(c.t.Context(), method, "/api/v1"+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Firefox/150")
	switch {
	case c.bearer != "":
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	case c.cookie != nil:
		req.Header.Set("Origin", origin)
		req.AddCookie(c.cookie)
	default:
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	c.handler.ServeHTTP(rec, req)
	for _, set := range rec.Result().Cookies() {
		if set.Name == httpapi.CookieName {
			c.cookie = set
		}
	}
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("%d %s: %v", rec.Code, rec.Body, err)
	}
	return v
}

func TestSignUpUseAndEndASessionOverHTTP(t *testing.T) {
	c, _ := newClient(t)
	invite, err := c.invitations.Bootstrap(t.Context(), "ada@example.org", identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	token := invite.Link[strings.Index(invite.Link, "#")+1:]

	rec := c.do(http.MethodPost, "/registration/options", map[string]string{"token": token, "displayName": "Ada", "passkeyName": "Laptop"})
	options := decode[api.RegistrationOptions](t, rec)
	raw, _ := json.Marshal(options.Options)
	answer := identitytest.Answer{Challenge: identitytest.Challenge(raw), CredentialID: []byte{1}, Handle: identitytest.Handle(raw)}
	var credential map[string]any
	if err := json.Unmarshal(answer.Encode(), &credential); err != nil {
		t.Fatal(err)
	}

	rec = c.do(http.MethodPost, "/registration", map[string]any{"ceremonyId": options.CeremonyId, "credential": credential})
	if rec.Code != http.StatusCreated {
		t.Fatalf("registration: %d %s", rec.Code, rec.Body)
	}
	if c.cookie == nil || !c.cookie.Secure || !c.cookie.HttpOnly || c.cookie.SameSite != http.SameSiteStrictMode || c.cookie.Path != "/" {
		t.Fatalf("session cookie %+v, want Secure, HttpOnly, SameSite=Strict, Path=/", c.cookie)
	}

	if me := decode[api.User](t, c.do(http.MethodGet, "/me", nil)); me.Email == nil || *me.Email != "ada@example.org" || me.Role != api.RoleAdmin {
		t.Errorf("me %+v", me)
	}
	sessions := decode[api.SessionList](t, c.do(http.MethodGet, "/me/sessions", nil))
	if len(sessions.Items) != 1 || !sessions.Items[0].Current || sessions.Items[0].UserAgent != "Firefox/150" {
		t.Errorf("sessions %+v", sessions)
	}

	stolen := c.cookie.Value
	if rec := c.do(http.MethodPost, "/logout", nil); rec.Code != http.StatusNoContent || c.cookie.MaxAge >= 0 || rec.Header().Get("Clear-Site-Data") != `"cache"` {
		t.Fatalf("logout: %d, cookie %+v, %v", rec.Code, c.cookie, rec.Header())
	}
	// A browser drops the cookie; a copy of the token must not work either.
	c.cookie = &http.Cookie{Name: httpapi.CookieName, Value: stolen}
	if rec := c.do(http.MethodGet, "/me", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("after logout: %d", rec.Code)
	}
}

func encode(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func decodeMap(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}
