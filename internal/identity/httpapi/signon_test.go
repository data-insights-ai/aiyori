// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	kitoauth "github.com/bds421/rho-kit/auth/oauth2/v2"
	"github.com/bds421/rho-kit/auth/oauth2/v2/oauth2test"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/httpapi"
	"github.com/data-insights-ai/aiyori/internal/identity/identitytest"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/oidc"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/signontest"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// signOnClient is a client whose service signs on through rho-kit's flow;
// the provider comes later, when its redirect URI is known.
func signOnClient(t *testing.T) (*client, *identity.Service, **oauth2test.Issuer) {
	t.Helper()
	var iss *oauth2test.Issuer
	calls := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) { return iss.Client().Transport.RoundTrip(r) })}
	flow, err := oidc.New(kitoauth.NewMemoryStateStore(), calls)
	if err != nil {
		t.Fatal(err)
	}
	c, service := newClientWith(t, []signon.Option{signon.WithFlow(flow, signontest.Secrets{})})
	return c, service, &iss
}

// browse follows a sign-on from its start to the callback's answer, as a
// browser would: the binding cookie goes back, no Origin comes along.
func (c *client) browse(iss *oauth2test.Issuer, start *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	c.t.Helper()
	target := decode[api.SignOnRedirectTarget](c.t, start).Url
	browser := iss.Client()
	browser.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(c.t.Context(), http.MethodGet, target, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	resp, err := browser.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	_ = resp.Body.Close()
	back, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		c.t.Fatal(err)
	}
	callback := httptest.NewRequestWithContext(c.t.Context(), http.MethodGet, back.RequestURI(), nil)
	for _, cookie := range start.Result().Cookies() {
		callback.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	c.handler.ServeHTTP(rec, callback)
	return rec
}

// addProvider has the admin add the local provider, which signs up
// example.com; the provider exists before the issuer, which needs its
// redirect URL.
func addProvider(t *testing.T, admin *client, iss **oauth2test.Issuer) api.SignOnProvider {
	t.Helper()
	rec := admin.do(http.MethodPost, "/sign-on/providers", map[string]any{
		"kind": "oidc", "name": "Example SSO", "issuer": "https://placeholder.example", "clientId": "aiyori", "clientSecret": "s3cret",
		"signUpDomains": []string{"Example.com"},
	})
	if rec.Code != http.StatusCreated || strings.Contains(rec.Body.String(), "s3cret") {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	provider := decode[api.SignOnProvider](t, rec)
	routes := "/api/v1/sign-on/providers/" + provider.Id.String()
	if !provider.HasSecret || provider.Kind != api.SignOnProviderKindOidc || len(provider.SignUpDomains) != 1 || provider.SignUpDomains[0] != "example.com" ||
		!strings.HasSuffix(provider.RedirectUrl, routes+"/callback") || !strings.HasSuffix(provider.BackChannelLogoutUrl, routes+"/logout") {
		t.Fatalf("provider %+v", provider)
	}
	*iss = oauth2test.NewIssuer(t, "aiyori", "s3cret", provider.RedirectUrl)
	if rec := admin.do(http.MethodPatch, "/sign-on/providers/"+provider.Id.String(), map[string]string{"issuer": (*iss).URL()}); rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	return provider
}

func TestSignOnOverHTTPWithTheLocalProvider(t *testing.T) {
	admin, service, iss := signOnClient(t)
	signUp(t, admin, service)
	provider := addProvider(t, admin, iss)

	visitor := &client{t: t, handler: admin.handler, invitations: admin.invitations}
	options := decode[api.SignOnOptions](t, visitor.do(http.MethodGet, "/sign-on", nil))
	if len(options.Providers) != 1 || options.Providers[0].Name != "Example SSO" {
		t.Fatalf("options %+v", options)
	}
	start := visitor.do(http.MethodPost, "/sign-on/providers/"+provider.Id.String()+"/start", map[string]string{"redirectTo": "/channels"})
	if start.Code != http.StatusOK {
		t.Fatalf("start: %d %s", start.Code, start.Body)
	}
	done := visitor.browse(*iss, start)
	if done.Code != http.StatusSeeOther || done.Header().Get("Location") != "/channels" {
		t.Fatalf("callback: %d %v %s", done.Code, done.Header(), done.Body)
	}
	visitor.cookie = sessionOf(done)
	if visitor.cookie == nil || visitor.cookie.SameSite != http.SameSiteStrictMode || !visitor.cookie.HttpOnly {
		t.Fatalf("session cookie %+v", visitor.cookie)
	}
	me := decode[api.User](t, visitor.do(http.MethodGet, "/me", nil))
	if me.Email == nil || *me.Email != "user@example.com" || me.Role != api.RoleMember {
		t.Fatalf("me %+v", me)
	}
	checkLinkedProviders(t, visitor, admin.store, provider, uuid.UUID(me.Id))

	again := visitor.browse(*iss, start)
	if again.Code != http.StatusSeeOther || !strings.HasPrefix(again.Header().Get("Location"), "/sign-in?signOn=failed") {
		t.Fatalf("a replayed callback: %d %v", again.Code, again.Header())
	}

	token := (*iss).LogoutToken(t, map[string]any{"sub": "user-1"})
	if rec := admin.logout(provider, token, "?logout_token="+url.QueryEscape(token)); rec.Code != http.StatusBadRequest {
		t.Fatalf("a token in the query: %d", rec.Code)
	}
	if rec := visitor.do(http.MethodGet, "/me", nil); rec.Code != http.StatusOK {
		t.Fatalf("a token in the query ended the session: %d", rec.Code)
	}
	if rec := admin.logout(provider, token, ""); rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("logout: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	if rec := visitor.do(http.MethodGet, "/me", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("the session outlived the logout: %d", rec.Code)
	}
	if rec := admin.logout(provider, token, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("a replayed logout: %d", rec.Code)
	}
}

// A token signed with a key the provider rotated to moments after its keys
// were fetched is answered 503 with Retry-After, so the provider retries
// once they may be fetched again, rather than 400 that it would not retry.
func TestALogoutWithAnUnfetchedKeyIsToBeRetried(t *testing.T) {
	admin, service, iss := signOnClient(t)
	signUp(t, admin, service)
	provider := addProvider(t, admin, iss)
	if rec := admin.logout(provider, (*iss).LogoutToken(t, map[string]any{"sub": "user-1"}), ""); rec.Code != http.StatusOK {
		t.Fatalf("logout: %d %s", rec.Code, rec.Body)
	}
	rotated := oauth2test.NewIssuer(t, "aiyori", "s3cret")
	rec := admin.logout(provider, rotated.LogoutToken(t, map[string]any{"sub": "user-1", "iss": (*iss).URL()}), "")
	retry, err := strconv.Atoi(rec.Header().Get("Retry-After"))
	if rec.Code != http.StatusServiceUnavailable || err != nil || retry < 1 || retry > 60 || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("a token with an unfetched key: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
}

func TestSignOnAdministrationNeedsASessionToGrantAccess(t *testing.T) {
	admin, service, _ := signOnClient(t)
	signUp(t, admin, service)
	key := admin.withKey(identity.ScopeIdentityRead, identity.ScopeIdentityWrite, identity.ScopeIdentityAdminRead, identity.ScopeIdentityAdminWrite)
	body := map[string]string{"name": "x", "issuer": "https://login.example", "clientId": "y"}
	if rec := key.do(http.MethodPost, "/sign-on/providers", body); rec.Code != http.StatusForbidden {
		t.Fatalf("an admin key added a provider: %d", rec.Code)
	}
	if rec := key.do(http.MethodPut, "/sign-on/rules", map[string]any{"ssoOnly": true}); rec.Code != http.StatusForbidden {
		t.Fatalf("an admin key set the rules: %d", rec.Code)
	}
	if rec := key.do(http.MethodGet, "/sign-on/providers", nil); rec.Code != http.StatusOK {
		t.Fatalf("an admin key lists providers: %d", rec.Code)
	}
	rec := admin.do(http.MethodPost, "/sign-on/providers", map[string]string{"name": "x", "issuer": "http://login.example", "clientId": "y"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("an http issuer: %d", rec.Code)
	}
}

// sessionOf is the session cookie an answer sets, or nil.
func sessionOf(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == httpapi.CookieName {
			return cookie
		}
	}
	return nil
}

// logout posts a provider's back-channel logout token as a provider does,
// form-encoded and without a cookie, with query after the path.
func (c *client) logout(provider api.SignOnProvider, token, query string) *httptest.ResponseRecorder {
	c.t.Helper()
	req := httptest.NewRequestWithContext(c.t.Context(), http.MethodPost, "/api/v1/sign-on/providers/"+provider.Id.String()+"/logout"+query,
		strings.NewReader(url.Values{"logout_token": {token}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	// This handler checks Origin; internal/app mounts the operation outside it.
	req.Header.Set("Origin", origin)
	rec := httptest.NewRecorder()
	c.handler.ServeHTTP(rec, req)
	return rec
}

// checkLinkedProviders: a link names its provider by id (and name) while
// the provider is configured, which the web app starts a fresh sign-on
// with; a link read while its provider is deleted (the links are read
// before the providers) names none.
func checkLinkedProviders(t *testing.T, visitor *client, store *identitytest.Store, provider api.SignOnProvider, user uuid.UUID) {
	t.Helper()
	links := decode[api.SignOnLinkList](t, visitor.do(http.MethodGet, "/me/sign-on-links", nil))
	if len(links.Items) != 1 || links.Items[0].ProviderName == nil || *links.Items[0].ProviderName != "Example SSO" ||
		links.Items[0].ProviderId == nil || *links.Items[0].ProviderId != provider.Id {
		t.Fatalf("links %+v", links)
	}
	gone := identity.SignOnLink{
		ID: uuid.New(), UserID: user, ProviderID: uuid.New(), Issuer: "https://gone.example", Subject: "user-1", CreatedAt: time.Now(),
	}
	if err := store.InsertSignOnLink(t.Context(), gone); err != nil {
		t.Fatal(err)
	}
	links = decode[api.SignOnLinkList](t, visitor.do(http.MethodGet, "/me/sign-on-links", nil))
	at := slices.IndexFunc(links.Items, func(l api.SignOnLink) bool { return uuid.UUID(l.Id) == gone.ID })
	if at < 0 || links.Items[at].ProviderId != nil || links.Items[at].ProviderName != nil {
		t.Fatalf("the link of a deleted provider: %+v", links)
	}
}
