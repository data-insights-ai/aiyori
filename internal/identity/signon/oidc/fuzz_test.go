// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package oidc

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"
	"uuid"

	kitoauth "github.com/bds421/rho-kit/auth/oauth2/v2"
	"github.com/bds421/rho-kit/auth/oauth2/v2/oauth2test"

	"github.com/data-insights-ai/aiyori/internal/identity/signon"
)

// FuzzOIDCResponse reads arbitrary ID token claims and userinfo as a
// sign-in does, and verifies arbitrary back-channel logout tokens. Its
// corpus is testdata/fuzz, with a genuine logout token of this run's
// provider added; go test -fuzz (make fuzz) explores further. Nothing
// panics; an answer has a subject of 1 to 255 bytes and only the groups
// the claim lists as strings; a logout token is admitted only as the
// genuine one says.
func FuzzOIDCResponse(f *testing.F) {
	iss := oauth2test.NewIssuer(f, "aiyori", "s3cret")
	flow, err := New(kitoauth.NewMemoryStateStore(), iss.Client())
	if err != nil {
		f.Fatal(err)
	}
	client := signon.SignOnClient{ProviderID: uuid.New(), Issuer: iss.URL(), ClientID: "aiyori"}
	want := signon.SignOnLogout{Issuer: iss.URL(), Subject: "abc", SID: "idp-1"}
	f.Add([]byte(`{"sub":"abc","email":"carol@example.org","email_verified":"true","groups":["a",1,null,"b"]}`), []byte(`{"picture":"https://x.example/p.png"}`),
		iss.LogoutToken(f, map[string]any{"sub": want.Subject, "sid": want.SID}))
	// An unsigned token (alg none) naming the provider, built here: as a
	// literal it would read as a leaked token to make secrets.
	unsigned := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`)) + "." +
		base64.RawURLEncoding.EncodeToString([]byte(`{"iss":"`+iss.URL()+`","aud":"aiyori","sub":"abc","events":{}}`)) + "."
	f.Add([]byte(`{"sub":"abc"}`), []byte(`null`), unsigned)
	f.Fuzz(func(t *testing.T, claims, userInfo []byte, logout string) {
		var res kitoauth.Result
		_ = json.Unmarshal(claims, &res.Claims)
		_ = json.Unmarshal(userInfo, &res.UserInfo)
		res.Subject, _ = res.Claims["sub"].(string)
		if a, err := answerOf(client.ProviderID, res); err == nil {
			raw, _ := res.Claims["groups"].([]any)
			var listed []string
			for _, v := range raw {
				if s, ok := v.(string); ok {
					listed = append(listed, strings.TrimSpace(s))
				}
			}
			if len(a.Subject) == 0 || len(a.Subject) > 255 || slices.ContainsFunc(a.Groups, func(g string) bool { return !slices.Contains(listed, g) }) {
				t.Fatalf("%s gave %+v", claims, a)
			}
		}
		_ = flow.VerifyLogout(t.Context(), client, logout, func(_ context.Context, got signon.SignOnLogout) error {
			if got != want {
				t.Fatalf("admitted %+v, the genuine token says %+v", got, want)
			}
			return nil
		})
	})
}
