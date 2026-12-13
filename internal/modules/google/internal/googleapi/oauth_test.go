// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi_test

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/bds421/rho-kit/auth/oauth2/v2"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/googleapi"
)

var app = googleapi.Credentials{ClientID: "client.apps.googleusercontent.com", ClientSecret: "secret"}

// callScope stands for the scopes the meetings module's calls ask for.
const callScope = "https://www.googleapis.com/auth/meetings.space.created"

// fakeSignIn answers Google's token endpoint for the code "code", with
// the client's secret and the verifier, and with an ID token at
// /google/token.
func fakeSignIn(t *testing.T) *httptest.Server {
	t.Helper()
	idToken := "e30." + base64.RawURLEncoding.EncodeToString([]byte(`{"iss":"https://accounts.google.com","aud":"`+app.ClientID+
		`","sub":"1234","email":"ada@example.org","email_verified":true}`)) + ".sig"
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("client_secret") != app.ClientSecret || r.FormValue("code_verifier") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"access_token":"access","refresh_token":"refresh","expires_in":3599,"scope":"`+callScope+`"}`)
	})
	mux.HandleFunc("POST /google/token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"access_token":"access","refresh_token":"refresh","expires_in":3599,"token_type":"Bearer","id_token":%q,`+
			`"scope":"https://www.googleapis.com/auth/userinfo.email openid %s https://www.googleapis.com/auth/calendar.readonly"}`, idToken, callScope)
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// The sign-in asks for the account's address, the scopes it is given and
// those of the accesses, offline, with PKCE, and the code is exchanged
// with the client's secret and the verifier.
func TestTheSignInAsksOfflineWithPKCE(t *testing.T) {
	srv := fakeSignIn(t)
	c := googleapi.New(srv.Client(), googleapi.WithBase(srv.URL))
	connector, err := oauth2.NewConnector(oauth2.NewMemoryStateStore(), oauth2.WithConnectorHTTPClient(srv.Client()))
	if err != nil {
		t.Fatal(err)
	}
	provider := c.OAuth(app, "https://chat.example.org/connectors/callback", []string{callScope}, google.AccessDrive)
	raw, err := connector.Start(t.Context(), oauth2.ConnectStart{Provider: provider, Binding: "session"})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	q := u.Query()
	if q.Get("scope") != "openid email "+callScope+" "+googleapi.ScopeDrive || q.Get("access_type") != "offline" || q.Get("prompt") != "consent" ||
		q.Get("code_challenge_method") != "S256" || q.Get("client_id") != app.ClientID || u.Path != "/o/oauth2/v2/auth" || len(q["access_type"]) != 1 {
		t.Errorf("authorize URL %s", raw)
	}
	resolve := func(context.Context, string) (oauth2.Provider, error) { return provider, nil }
	done, err := connector.Finish(t.Context(), "session", oauth2.Answer{State: q.Get("state"), Code: "code", Iss: "https://accounts.google.com"}, resolve)
	if err != nil || done.Token.AccessToken != "access" || done.Token.RefreshToken != "refresh" {
		t.Fatalf("%+v %v", done, err)
	}
}

// Google names itself in its answer (iss, RFC 9207, which its discovery
// announces): an answer so named finishes and its ID token names the
// account; one naming another issuer, or none, is refused before the code
// goes anywhere.
func TestGooglesAnswerNamingItselfFinishes(t *testing.T) {
	srv := fakeSignIn(t)
	c := googleapi.New(srv.Client(), googleapi.WithBase(srv.URL))
	connector, err := oauth2.NewConnector(oauth2.NewMemoryStateStore(), oauth2.WithConnectorHTTPClient(srv.Client()))
	if err != nil {
		t.Fatal(err)
	}
	provider := c.OAuth(app, "https://chat.example.org/connectors/callback", []string{callScope})
	provider.TokenURL = srv.URL + "/google/token"
	resolve := func(context.Context, string) (oauth2.Provider, error) { return provider, nil }
	finish := func(iss string) (oauth2.Connected, error) {
		raw, err := connector.Start(t.Context(), oauth2.ConnectStart{Provider: provider, Binding: "session"})
		if err != nil {
			t.Fatal(err)
		}
		u, _ := url.Parse(raw)
		return connector.Finish(t.Context(), "session", oauth2.Answer{State: u.Query().Get("state"), Code: "4/0Ab", Iss: iss}, resolve)
	}
	done, err := finish("https://accounts.google.com")
	if err != nil {
		t.Fatalf("Google's answer: %v", err)
	}
	if a, err := c.Account(done.Token, app.ClientID); err != nil || a.Address != "ada@example.org" || a.Subject != "1234" {
		t.Errorf("account %+v %v", a, err)
	}
	for _, iss := range []string{"https://evil.example", ""} {
		if _, err := finish(iss); !errors.Is(err, oauth2.ErrIssuerMismatch) {
			t.Errorf("iss %q: %v", iss, err)
		}
	}
	if strings.Contains(c.RevocationURL(), "googleapis.com") {
		t.Errorf("revocation at %s, not the fake", c.RevocationURL())
	}
}
