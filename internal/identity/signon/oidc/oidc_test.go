// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package oidc_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	kitoauth "github.com/bds421/rho-kit/auth/oauth2/v2"
	"github.com/bds421/rho-kit/auth/oauth2/v2/oauth2test"
	"github.com/bds421/rho-kit/core/v2/redact"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/browser"
	"github.com/data-insights-ai/aiyori/internal/identity/signon/oidc"
)

// signIn runs Start, the provider and Finish against rho-kit's local
// provider and returns the answer, for a sign-in that uses the provider's
// own session.
func signIn(
	t *testing.T, iss *oauth2test.Issuer, flow *oidc.Flow, client signon.SignOnClient, lookup func(context.Context, uuid.UUID) (signon.SignOnClient, error),
) (signon.SignOnAnswer, error) {
	t.Helper()
	return signInAs(t, iss, flow, signon.SignOnRequest{Client: client, Data: `{"k":"sign-in"}`, RedirectTo: "/channels"}, lookup)
}

// signInAs is signIn of req. Only a fresh one asks the provider to
// authenticate again, which rho-kit checks against the answer's auth_time.
func signInAs(
	t *testing.T, iss *oauth2test.Issuer, flow *oidc.Flow, req signon.SignOnRequest, lookup func(context.Context, uuid.UUID) (signon.SignOnClient, error),
) (signon.SignOnAnswer, error) {
	t.Helper()
	start := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/start", nil)
	target, err := flow.Start(t.Context(), exchange{start, r}, req)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	asked := u.Query().Get("prompt") == "login" && u.Query().Get("max_age") == "0"
	if req.Fresh != asked || !req.Fresh && (u.Query().Has("prompt") || u.Query().Has("max_age")) {
		t.Fatalf("start %q of a fresh sign-in %v", target, req.Fresh)
	}
	return flow.Finish(t.Context(), exchange{httptest.NewRecorder(), callback(t, iss, target, start)}, lookup)
}

// callback is the request the browser comes back with from the local
// provider, which signs in at once, to the start's target.
func callback(t *testing.T, iss *oauth2test.Issuer, target string, start *httptest.ResponseRecorder) *http.Request {
	t.Helper()
	browser := iss.Client()
	browser.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	location, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	back := httptest.NewRequestWithContext(t.Context(), http.MethodGet, location.RequestURI(), nil)
	for _, c := range start.Result().Cookies() {
		back.AddCookie(c)
	}
	return back
}

// exchange is a browser as httpapi hands it on.
type exchange struct {
	w http.ResponseWriter
	r *http.Request
}

func (e exchange) ResponseWriter() http.ResponseWriter { return e.w }
func (e exchange) Request() *http.Request              { return e.r }

func TestABrowserWithoutAnExchangeIsRefused(t *testing.T) {
	flow, err := oidc.New(kitoauth.NewMemoryStateStore(), http.DefaultClient)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := flow.Start(t.Context(), nil, signon.SignOnRequest{}); !errors.Is(err, browser.ErrNoExchange) {
		t.Fatalf("err = %v", err)
	}
}

func TestASignInAtTheLocalProviderGivesTheVerifiedPerson(t *testing.T) {
	id := uuid.New()
	redirect := "https://chat.example/api/v1/sign-on/providers/" + id.String() + "/callback"
	iss := oauth2test.NewIssuer(t, "aiyori", "s3cret", redirect)
	iss.SetClaims(map[string]any{"sub": "abc", "email": "Carol@example.org", "email_verified": "true", "name": "Carol", "sid": "idp-1",
		"hd": "example.org", "tid": "t-1", "oid": "o-1", "xms_edov": true, "groups": []any{" ops ", "ops", 7, "dev"},
		"picture": "https://lh3.googleusercontent.com/a/x=s96-c"})
	flow, err := oidc.New(kitoauth.NewMemoryStateStore(), iss.Client())
	if err != nil {
		t.Fatal(err)
	}
	client := signon.SignOnClient{ProviderID: id, Issuer: iss.URL(), ClientID: "aiyori", ClientSecret: "s3cret", RedirectURL: redirect}
	answer, err := signIn(t, iss, flow, client, func(_ context.Context, got uuid.UUID) (signon.SignOnClient, error) {
		if got != id {
			return signon.SignOnClient{}, identity.ErrNotFound
		}
		return client, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if answer.ProviderID != id || answer.Issuer != iss.URL() || answer.Subject != "abc" || answer.SID != "idp-1" || !answer.EmailVerified ||
		answer.Email != "Carol@example.org" || answer.Name != "Carol" || answer.RedirectTo != "/channels" || answer.Data != `{"k":"sign-in"}` ||
		answer.HostedDomain != "example.org" || answer.TenantID != "t-1" || answer.ObjectID != "o-1" || !answer.EmailDomainVerified ||
		!slices.Equal(answer.Groups, []string{"ops", "dev"}) || answer.GroupsOverage || answer.Picture != "https://lh3.googleusercontent.com/a/x=s96-c" {
		t.Fatalf("answer %+v", answer)
	}
}

// A fresh sign-in asks the provider to authenticate the person again and
// takes its answer, whose auth_time is after the start; a plain one asks
// nothing (signInAs checks the start).
func TestAFreshSignInAsksTheProviderToAuthenticateAgain(t *testing.T) {
	id := uuid.New()
	redirect := "https://chat.example/api/v1/sign-on/providers/" + id.String() + "/callback"
	iss := oauth2test.NewIssuer(t, "aiyori", "s3cret", redirect)
	iss.SetClaims(map[string]any{"sub": "abc", "email": "carol@example.org", "email_verified": "true"})
	flow, err := oidc.New(kitoauth.NewMemoryStateStore(), iss.Client())
	if err != nil {
		t.Fatal(err)
	}
	client := signon.SignOnClient{ProviderID: id, Issuer: iss.URL(), ClientID: "aiyori", ClientSecret: "s3cret", RedirectURL: redirect}
	lookup := func(context.Context, uuid.UUID) (signon.SignOnClient, error) { return client, nil }
	for _, fresh := range []bool{true, false} {
		answer, err := signInAs(t, iss, flow, signon.SignOnRequest{Client: client, Data: `{"k":"sign-in"}`, Fresh: fresh}, lookup)
		if err != nil || answer.Subject != "abc" {
			t.Errorf("a sign-in, fresh %v: %+v, %v", fresh, answer, err)
		}
	}
}

// Google keeps the picture out of some ID tokens: its userinfo endpoint,
// asked for Google alone, fills it for the same subject; the ID token's
// picture wins, and another provider is sent no userinfo request.
func TestAPictureMissingFromTheIDTokenComesFromGooglesUserinfo(t *testing.T) {
	const fromToken, fromUserinfo = "https://lh3.googleusercontent.com/a/x", "https://lh3.googleusercontent.com/a/y"
	for name, c := range map[string]struct {
		kind     signon.ProviderKind
		token    string
		userInfo map[string]any
		want     string
		asks     int
	}{
		"Google, none in the token":    {signon.KindGoogle, "", map[string]any{"sub": "abc", "picture": fromUserinfo}, fromUserinfo, 1},
		"Google, another subject":      {signon.KindGoogle, "", map[string]any{"sub": "xyz", "picture": fromUserinfo}, "", 1},
		"Google, the token's wins":     {signon.KindGoogle, fromToken, map[string]any{"sub": "abc", "picture": fromUserinfo}, fromToken, 1},
		"another provider, no request": {signon.KindOIDC, "", map[string]any{"sub": "abc", "picture": fromUserinfo}, "", 0},
	} {
		t.Run(name, func(t *testing.T) {
			id := uuid.New()
			redirect := "https://chat.example/api/v1/sign-on/providers/" + id.String() + "/callback"
			iss := oauth2test.NewIssuer(t, "aiyori", "s3cret", redirect)
			claims := map[string]any{"sub": "abc", "email": "carol@example.org", "email_verified": true}
			if c.token != "" {
				claims["picture"] = c.token
			}
			iss.SetClaims(claims)
			iss.SetUserInfo(c.userInfo)
			flow, err := oidc.New(kitoauth.NewMemoryStateStore(), iss.Client())
			if err != nil {
				t.Fatal(err)
			}
			client := signon.SignOnClient{ProviderID: id, Kind: c.kind, Issuer: iss.URL(), ClientID: "aiyori", ClientSecret: "s3cret", RedirectURL: redirect}
			answer, err := signIn(t, iss, flow, client, func(context.Context, uuid.UUID) (signon.SignOnClient, error) { return client, nil })
			if err != nil || answer.Picture != c.want || iss.UserInfoAsks() != c.asks {
				t.Fatalf("picture %q, %d requests, %v; want %q, %d", answer.Picture, iss.UserInfoAsks(), err, c.want, c.asks)
			}
		})
	}
}

// Entra's groups overage points elsewhere and lists none: reported.
func TestAGroupsOverageIsReported(t *testing.T) {
	id := uuid.New()
	redirect := "https://chat.example/api/v1/sign-on/providers/" + id.String() + "/callback"
	iss := oauth2test.NewIssuer(t, "aiyori", "s3cret", redirect)
	iss.SetClaims(map[string]any{"sub": "abc", "hasgroups": true})
	flow, err := oidc.New(kitoauth.NewMemoryStateStore(), iss.Client())
	if err != nil {
		t.Fatal(err)
	}
	client := signon.SignOnClient{ProviderID: id, Issuer: iss.URL(), ClientID: "aiyori", ClientSecret: "s3cret", RedirectURL: redirect}
	answer, err := signIn(t, iss, flow, client, func(context.Context, uuid.UUID) (signon.SignOnClient, error) { return client, nil })
	if err != nil || !answer.GroupsOverage || answer.Groups != nil {
		t.Fatalf("overage %+v, %v", answer, err)
	}
}

func TestAProviderRemovedOrAWrongSecretEndsTheSignIn(t *testing.T) {
	id := uuid.New()
	redirect := "https://chat.example/api/v1/sign-on/providers/" + id.String() + "/callback"
	iss := oauth2test.NewIssuer(t, "aiyori", "s3cret", redirect)
	flow, err := oidc.New(kitoauth.NewMemoryStateStore(), iss.Client())
	if err != nil {
		t.Fatal(err)
	}
	client := signon.SignOnClient{ProviderID: id, Issuer: iss.URL(), ClientID: "aiyori", ClientSecret: "s3cret", RedirectURL: redirect}
	if _, err := signIn(t, iss, flow, client, func(context.Context, uuid.UUID) (signon.SignOnClient, error) {
		return signon.SignOnClient{}, identity.ErrNotFound
	}); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("a removed provider: %v", err)
	}
	wrong := client
	wrong.ClientSecret = "nope"
	_, err = signIn(t, iss, flow, client, func(context.Context, uuid.UUID) (signon.SignOnClient, error) { return wrong, nil })
	if !errors.Is(err, kitoauth.ErrCodeExchange) {
		t.Fatalf("a wrong secret: %v", err)
	}
}

func TestALogoutTokenVerifiesOnceForItsOwnClient(t *testing.T) {
	iss := oauth2test.NewIssuer(t, "aiyori", "s3cret")
	flow, err := oidc.New(kitoauth.NewMemoryStateStore(), iss.Client())
	if err != nil {
		t.Fatal(err)
	}
	client := signon.SignOnClient{ProviderID: uuid.New(), Issuer: iss.URL(), ClientID: "aiyori"}
	token := iss.LogoutToken(t, map[string]any{"sub": "abc", "sid": "idp-1"})
	var got signon.SignOnLogout
	err = flow.VerifyLogout(t.Context(), client, token, func(_ context.Context, l signon.SignOnLogout) error { got = l; return nil })
	if err != nil || got != (signon.SignOnLogout{Issuer: iss.URL(), Subject: "abc", SID: "idp-1"}) {
		t.Fatalf("logout %+v, %v", got, err)
	}
	if err := flow.VerifyLogout(t.Context(), client, token, admitAll); !errors.Is(err, identity.ErrLogoutReplayed) {
		t.Fatalf("a replay: %v", err)
	}
	other := client
	other.ClientID = "someone-else"
	if err := flow.VerifyLogout(t.Context(), other, iss.LogoutToken(t, map[string]any{"sub": "abc"}), admitAll); !errors.Is(err, identity.ErrLogoutInvalid) {
		t.Fatalf("another client's token: %v", err)
	}
}

func admitAll(context.Context, signon.SignOnLogout) error { return nil }

// A logout the service refused (its budget spent) may come again, and a
// replay never reaches the service.
func TestARefusedLogoutMayComeAgain(t *testing.T) {
	iss := oauth2test.NewIssuer(t, "aiyori", "s3cret")
	flow, err := oidc.New(kitoauth.NewMemoryStateStore(), iss.Client())
	if err != nil {
		t.Fatal(err)
	}
	client := signon.SignOnClient{ProviderID: uuid.New(), Issuer: iss.URL(), ClientID: "aiyori"}
	token := iss.LogoutToken(t, map[string]any{"sub": "abc"})
	refuse := func(context.Context, signon.SignOnLogout) error { return identity.ErrRateLimited }
	if err := flow.VerifyLogout(t.Context(), client, token, refuse); !errors.Is(err, identity.ErrRateLimited) {
		t.Fatalf("a refused logout: %v", err)
	}
	if err := flow.VerifyLogout(t.Context(), client, token, admitAll); err != nil {
		t.Fatalf("the same token again: %v", err)
	}
	if err := flow.VerifyLogout(t.Context(), client, token, refuse); !errors.Is(err, identity.ErrLogoutReplayed) {
		t.Fatalf("a replay reached the service: %v", err)
	}
}

// A token signed with a key the provider did not have at the last fetch,
// which was moments ago, asks the provider to retry: after a key rotation
// it is heard once the keys may be fetched again. The clock stands still,
// so the last fetch stays moments ago however slow the machine is.
func TestALogoutWithAnUnfetchedKeyIsRetried(t *testing.T) {
	iss := oauth2test.NewIssuer(t, "aiyori", "s3cret")
	rotated := oauth2test.NewIssuer(t, "aiyori", "s3cret")
	now := time.Now()
	flow, err := oidc.New(kitoauth.NewMemoryStateStore(), iss.Client(), kitoauth.WithFlowClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	client := signon.SignOnClient{ProviderID: uuid.New(), Issuer: iss.URL(), ClientID: "aiyori"}
	if err := flow.VerifyLogout(t.Context(), client, iss.LogoutToken(t, map[string]any{"sub": "abc"}), admitAll); err != nil {
		t.Fatal(err)
	}
	err = flow.VerifyLogout(t.Context(), client, rotated.LogoutToken(t, map[string]any{"sub": "abc", "iss": iss.URL()}), admitAll)
	busy, ok := errors.AsType[*identity.LogoutKeysBusyError](err)
	if !ok || busy.RetryAfter != time.Minute {
		t.Fatalf("a token with an unfetched key: %v", err)
	}
}

// failingKeys answers every request but discovery with 404, so the
// provider's key set cannot be fetched.
type failingKeys struct{ next http.RoundTripper }

func (f failingKeys) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.Contains(r.URL.Path, "/.well-known/") {
		return f.next.RoundTrip(r)
	}
	return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody, Header: http.Header{}, Request: r}, nil
}

// A provider whose key set cannot be fetched gets a retry, and the busy
// answer carries why, so the service can warn of a key set URL that
// fails instead of taking it for a key rotation.
func TestALogoutWhoseKeySetFailsCarriesTheCause(t *testing.T) {
	iss := oauth2test.NewIssuer(t, "aiyori", "s3cret")
	client := iss.Client()
	client.Transport = failingKeys{next: client.Transport}
	flow, err := oidc.New(kitoauth.NewMemoryStateStore(), client)
	if err != nil {
		t.Fatal(err)
	}
	provider := signon.SignOnClient{ProviderID: uuid.New(), Issuer: iss.URL(), ClientID: "aiyori"}
	err = flow.VerifyLogout(t.Context(), provider, iss.LogoutToken(t, map[string]any{"sub": "abc"}), admitAll)
	busy, ok := errors.AsType[*identity.LogoutKeysBusyError](err)
	if !ok || busy.RetryAfter <= 0 || busy.Cause == nil {
		t.Fatalf("a token whose keys cannot be fetched: %v", err)
	}
	if msg := redact.SafeMessages(busy.Cause); !strings.Contains(msg, "status 404") {
		t.Fatalf("the cause %q does not say why", msg)
	}
}
