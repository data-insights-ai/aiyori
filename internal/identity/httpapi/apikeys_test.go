// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/httpapi"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
)

// signUp registers ada as admin and leaves the client with her session.
func signUp(t *testing.T, c *client, service *identity.Service) {
	t.Helper()
	signUpAs(t, c, service, "ada@example.org", identity.RoleAdmin, 1)
}

// signUpAs registers an account for email in c's session; credential
// tells its passkey apart from others.
func signUpAs(t *testing.T, c *client, service *identity.Service, email string, role identity.Role, credential byte) {
	t.Helper()
	invite, err := c.invitations.Bootstrap(t.Context(), email, role)
	if err != nil {
		t.Fatal(err)
	}
	registerWith(t, c, invite.Link, credential)
}

// registerWith registers c with the invitation link.
func registerWith(t *testing.T, c *client, link string, credential byte) {
	t.Helper()
	token := link[strings.Index(link, "#")+1:]
	options := decode[api.RegistrationOptions](t, c.do(http.MethodPost, "/registration/options",
		map[string]string{"token": token, "displayName": "Ada", "passkeyName": "Laptop"}))
	raw := encode(t, options.Options)
	answer := identitytest.Answer{Challenge: identitytest.Challenge(raw), CredentialID: []byte{credential}, Handle: identitytest.Handle(raw)}
	rec := c.do(http.MethodPost, "/registration", map[string]any{"ceremonyId": options.CeremonyId, "credential": decodeMap(t, answer.Encode())})
	if rec.Code != http.StatusCreated {
		t.Fatalf("registration: %d %s", rec.Code, rec.Body)
	}
}

func (c *client) withKey(scopes ...string) *client {
	c.t.Helper()
	rec := c.do(http.MethodPost, "/me/api-keys", map[string]any{"name": "agent", "scopes": scopes})
	if rec.Code != http.StatusCreated {
		c.t.Fatalf("create key: %d %s", rec.Code, rec.Body)
	}
	return &client{t: c.t, handler: c.handler, invitations: c.invitations, bearer: decode[api.IssuedApiKey](c.t, rec).Token}
}

func TestAKeyWorksWithinItsScopesOverHTTP(t *testing.T) {
	c, service := newClient(t)
	signUp(t, c, service)
	reader := c.withKey(identity.ScopeIdentityRead)

	if rec := reader.do(http.MethodGet, "/me", nil); rec.Code != http.StatusOK {
		t.Errorf("GET /me with a read key: %d %s", rec.Code, rec.Body)
	}
	if rec := reader.do(http.MethodGet, "/directory?q=ad&limit=5", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Ada"`) {
		t.Errorf("search the directory with a read key: %d %s", rec.Code, rec.Body)
	}
	rec := reader.do(http.MethodGet, "/users", nil)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "needs the scope identity:admin-read") {
		t.Errorf("list accounts with a read key: %d %s", rec.Code, rec.Body)
	}
	if rec := reader.do(http.MethodGet, "/me/sessions", nil); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "browser session") {
		t.Errorf("sessions with a key: %d %s", rec.Code, rec.Body)
	}
	if rec := reader.do(http.MethodPost, "/me/api-keys", map[string]any{
		"name": "x", "scopes": []string{identity.ScopeIdentityRead},
	}); rec.Code != http.StatusForbidden {
		t.Errorf("a key minting a key: %d", rec.Code)
	}

	admin := c.withKey(identity.ScopeIdentityAdminRead, identity.ScopeIdentityAdminWrite)
	if rec := admin.do(http.MethodGet, "/users", nil); rec.Code != http.StatusOK {
		t.Errorf("list accounts with an admin key, no Origin: %d %s", rec.Code, rec.Body)
	}
	// An invitation becomes a passkey and a session, which would outlive the key.
	rec = admin.do(http.MethodPost, "/invites", map[string]any{"items": []map[string]string{{"email": "eve@example.org", "role": "admin"}}})
	if rec.Code != http.StatusForbidden {
		t.Errorf("invite with an admin key: %d, want 403", rec.Code)
	}
}

func TestAWrongKeyIsNotAnonymous(t *testing.T) {
	c, _ := newClient(t)
	for _, header := range []string{"aiyori_x_y", "Basic YWRhOg=="} {
		c.bearer = header
		if rec := c.do(http.MethodGet, "/health", nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%q on a public operation: %d, want 401", header, rec.Code)
		}
	}
}

// The scopes come from the contract: only those that grant an operation
// a key may call (no audit:read, whose operations are all admin, no
// system:write, whose one operation, reportClientError, takes a browser
// session only), without the server's own SCIM scopes; each with its
// area, level, group and roles. An area's admin scopes are in the
// administration group, an admin's only, where an admin operation needs
// them (audit:admin-read, no audit:admin-write) or x-admin-rights names
// the level (chat:admin-write), and nowhere else (no chat:admin-read, no
// notifications:admin-read).
func TestTheScopesComeFromTheContract(t *testing.T) {
	c, service := newClient(t)
	signUp(t, c, service)
	list := decode[api.ApiKeyScopeList](t, c.do(http.MethodGet, "/api-key-scopes", nil))
	var names []string
	byName := map[string]api.ApiKeyScope{}
	for _, s := range list.Items {
		names = append(names, s.Scope)
		byName[s.Scope] = s
	}
	want := "system:read identity:read identity:write workspace:read chat:read chat:write notifications:read notifications:write " +
		"proposals:read proposals:write integrations:read integrations:write compliance:read compliance:write assistant:read " +
		"assistant:write billing:read billing:write skill:read skill:write assistant-confirmation:write connector:read connector:write " +
		"datasets:read datasets:write dictation:read dictation:write channel-documents:read channel-documents:write encryption:read encryption:write " +
		"calendar:read calendar:write drive:read drive:write " +
		"documents:read documents:write my-mail:read my-mail:write holds:read holds:write agent:read agent:write meetings:write " +
		"memory:read memory:write scanning:read schedule:read schedule:write template:read template:write workflow:read workflow:write " +
		"identity:admin-read identity:admin-write " +
		"workspace:admin-read workspace:admin-write chat:admin-write audit:admin-read integrations:admin-read " +
		"integrations:admin-write compliance:admin-write assistant:admin-read assistant:admin-write billing:admin-read " +
		"billing:admin-write skill:admin-read skill:admin-write connector:admin-read connector:admin-write " +
		"datasets:admin-read datasets:admin-write " +
		"dictation:admin-write channel-documents:admin-read channel-documents:admin-write agent:admin-read agent:admin-write " +
		"scanning:admin-write scim:admin-read scim:admin-write template:admin-read template:admin-write workflow:admin-read workflow:admin-write"
	if strings.Join(names, " ") != want {
		t.Errorf("scopes %v", names)
	}
	chat, holds, admin := byName[identity.ScopeChatWrite], byName[identity.ScopeHoldsRead], byName[identity.ScopeChatAdminWrite]
	if chat.Area != "chat" || chat.Level != api.ApiKeyScopeLevelWrite || chat.Group != api.ApiKeyScopeGroupConversations || len(chat.Roles) != 4 {
		t.Errorf("chat:write %+v", chat)
	}
	if holds.Group != api.ApiKeyScopeGroupAdministration || !slices.Equal(holds.Roles, []api.Role{api.RoleCompliance}) {
		t.Errorf("holds:read %+v", holds)
	}
	if admin.Area != "chat" || admin.Level != api.ApiKeyScopeLevelWrite ||
		admin.Group != api.ApiKeyScopeGroupAdministration || !slices.Equal(admin.Roles, []api.Role{api.RoleAdmin}) {
		t.Errorf("chat:admin-write %+v", admin)
	}
}

// A key never carries a scope its owner's role may not: an admin is no
// compliance account, so not the holds'.
func TestAKeyCarriesOnlyItsRolesScopes(t *testing.T) {
	c, service := newClient(t)
	signUp(t, c, service)
	rec := c.do(http.MethodPost, "/me/api-keys", map[string]any{"name": "agent", "scopes": []string{identity.ScopeHoldsRead}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("holds:read for an admin: %d %s", rec.Code, rec.Body)
	}
	rec = c.do(http.MethodPost, "/me/api-keys", map[string]any{"name": "agent", "scopes": []string{"audit:read"}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("audit:read, which grants nothing: %d %s", rec.Code, rec.Body)
	}
}

// The contract's admin scopes are the ones identity checks admin rights
// by.
func TestAdminScopesAreIdentitys(t *testing.T) {
	for _, scope := range []string{identity.ScopeChatRead, identity.ScopeIdentityWrite} {
		if api.AdminScope(scope) != identity.AdminScope(scope) || !identity.IsAdminScope(api.AdminScope(scope)) || identity.IsAdminScope(scope) {
			t.Errorf("%s: api %q, identity %q", scope, api.AdminScope(scope), identity.AdminScope(scope))
		}
	}
}

// A command answer is an assistant's output: a key with the assistant
// scopes translates or revises a draft and reads and hides the answer, a
// key with the integrations scopes alone reaches none of it, though it
// runs commands; a key with assistant:read alone revises no draft. A
// guest translates, but revises no draft (docs/explanation/guests.md: personal assistants
// are closed to guests).
func TestCommandAnswersTakeTheAssistantScopes(t *testing.T) {
	scopes, err := httpapi.LoadScopes()
	if err != nil {
		t.Fatal(err)
	}
	pass := func(context.Context, http.ResponseWriter, *http.Request, any) (any, error) { return nil, nil }
	call := func(operation string, keyScopes ...string) error {
		ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), KeyID: uuid.NewV7(), Scopes: keyScopes})
		_, err := scopes.Middleware()(pass, operation)(ctx, nil, nil, nil)
		return err
	}
	for _, op := range []string{"TranslateMessage", "ReviseDraft", "GetCommandAnswer", "DismissCommandAnswer"} {
		if err := call(op, identity.ScopeAssistantRead, identity.ScopeAssistantWrite); err != nil {
			t.Errorf("%s with the assistant scopes: %v", op, err)
		}
		if err := call(op, identity.ScopeIntegrationsRead, identity.ScopeIntegrationsWrite); !errors.Is(err, httpapi.ErrKeyNotAllowed) {
			t.Errorf("%s with the integrations scopes: %v", op, err)
		}
	}
	if err := call("RunCommand", identity.ScopeIntegrationsWrite); err != nil {
		t.Errorf("runCommand with integrations:write: %v", err)
	}
	if err := call("ReviseDraft", identity.ScopeAssistantRead, identity.ScopeChatRead); !errors.Is(err, httpapi.ErrKeyNotAllowed) {
		t.Errorf("reviseDraft without assistant:write: %v", err)
	}
	guest := func(operation string) error {
		ctx := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleGuest, SessionID: uuid.NewV7()})
		_, err := scopes.Middleware()(pass, operation)(ctx, nil, nil, nil)
		return err
	}
	if err := guest("TranslateMessage"); err != nil {
		t.Errorf("a guest translates: %v", err)
	}
	if err := guest("ReviseDraft"); !errors.Is(err, httpapi.ErrGuestNotAllowed) {
		t.Errorf("a guest revises a draft: %v", err)
	}
}

// A key's call carries the read handle of an invocation it presents
// (Aiyori-Invocation) for the invocations module to check; a browser
// session's never does.
func TestAKeysCallCarriesTheInvocationHandle(t *testing.T) {
	c, service := newClient(t)
	signUp(t, c, service)
	key := c.withKey(identity.ScopeIdentityRead).bearer
	var got []string
	probe := httpapi.Authenticate(service, origin, func(w http.ResponseWriter, _ *http.Request, err error) {
		t.Errorf("refused: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
	})(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		p, _ := identity.PrincipalFrom(r.Context())
		got = append(got, p.Invocation)
	}))
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set(identity.InvocationHeader, "the-handle")
	probe.ServeHTTP(httptest.NewRecorder(), req)
	if len(got) != 1 || got[0] != "the-handle" {
		t.Errorf("the key's call carries %q", got)
	}
	session := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", nil)
	session.AddCookie(c.cookie)
	session.Header.Set(identity.InvocationHeader, "the-handle")
	probe.ServeHTTP(httptest.NewRecorder(), session)
	if len(got) != 2 || got[1] != "" {
		t.Errorf("a session's call carries %q", got)
	}
}
