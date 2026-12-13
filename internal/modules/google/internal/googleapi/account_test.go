// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi_test

import (
	"encoding/base64"
	"net/http"
	"testing"

	xoauth2 "golang.org/x/oauth2"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/googleapi"
)

// An account is known by Google's subject beside its address, from the
// ID token of a sign-in for this client.
func TestAnAccountIsItsSubjectAndAddress(t *testing.T) {
	t.Parallel()
	c := googleapi.New(http.DefaultClient)
	claims := `{"iss":"https://accounts.google.com","aud":"client","sub":"1234","email":"Ada@Example.org","email_verified":true}`
	part := base64.RawURLEncoding.EncodeToString([]byte(claims))
	tok := (&xoauth2.Token{AccessToken: "access"}).WithExtra(map[string]any{"id_token": "e30." + part + ".sig"})
	if got, err := c.Account(tok, "client"); err != nil || got != (google.AccountID{Address: "ada@example.org", Subject: "1234"}) {
		t.Errorf("signed in %+v %v", got, err)
	}
	if _, err := c.Account(tok, "another"); err == nil {
		t.Error("another client's ID token was taken")
	}
}
