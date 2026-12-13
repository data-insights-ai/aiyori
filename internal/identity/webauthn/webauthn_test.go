// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webauthn_test

import (
	"encoding/json/v2"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/webauthn"
)

// creationOptions is the inner PublicKeyCredentialCreationOptions, the shape
// PublicKeyCredential.parseCreationOptionsFromJSON takes.
type creationOptions struct {
	Challenge string `json:"challenge"`
	RP        struct {
		ID string `json:"id"`
	} `json:"rp"`
	User struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"user"`
	AuthenticatorSelection struct {
		ResidentKey      string `json:"residentKey"`
		UserVerification string `json:"userVerification"`
	} `json:"authenticatorSelection"`
	ExcludeCredentials []struct {
		ID string `json:"id"`
	} `json:"excludeCredentials"`
}

func newAuthenticator(t *testing.T) *webauthn.Authenticator {
	t.Helper()
	a, err := webauthn.New("chat.example", "https://chat.example")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestRegistrationAsksForADiscoverableVerifiedPasskey(t *testing.T) {
	a := newAuthenticator(t)
	user := identity.User{ID: uuid.New(), Email: "ada@example.org", DisplayName: "Ada", Handle: make([]byte, 32)}
	existing := identity.Passkey{Credential: identity.Credential{
		ID: []byte("old"), Data: []byte(`{"id":"b2xk","publicKey":"","attestationType":"none"}`),
	}}

	raw, state, err := a.BeginRegistration(user, []identity.Passkey{existing})
	if err != nil {
		t.Fatal(err)
	}
	var o creationOptions
	if err := json.Unmarshal(raw, &o); err != nil {
		t.Fatalf("options are not WebAuthn JSON: %v\n%s", err, raw)
	}
	p := o
	if p.RP.ID != "chat.example" || p.User.Name != "ada@example.org" || p.Challenge == "" {
		t.Errorf("options %+v", p)
	}
	if p.AuthenticatorSelection.ResidentKey != "required" || p.AuthenticatorSelection.UserVerification != "required" {
		t.Errorf("authenticator selection %+v, want a discoverable, verified passkey", p.AuthenticatorSelection)
	}
	if len(p.ExcludeCredentials) != 1 {
		t.Errorf("excluded %v, want the existing passkey", p.ExcludeCredentials)
	}
	if len(state) == 0 {
		t.Error("no ceremony state")
	}
	if _, err := a.FinishRegistration(user, nil, state, []byte(`{"id":"forged"}`)); err == nil {
		t.Error("a forged answer was accepted")
	}
}

func TestSignInNamesNoAccount(t *testing.T) {
	a := newAuthenticator(t)
	raw, state, err := a.BeginLogin(nil)
	if err != nil {
		t.Fatal(err)
	}
	var o struct {
		Challenge        string `json:"challenge"`
		RPID             string `json:"rpId"`
		UserVerification string `json:"userVerification"`
		AllowCredentials []any  `json:"allowCredentials"`
	}
	if err := json.Unmarshal(raw, &o); err != nil {
		t.Fatal(err)
	}
	if o.RPID != "chat.example" || o.UserVerification != "required" || len(o.AllowCredentials) != 0 {
		t.Errorf("sign-in options %+v", o)
	}
	owner := func([]byte) (identity.User, []identity.Passkey, error) {
		return identity.User{}, nil, identity.ErrNotFound
	}
	if _, _, err := a.FinishLogin(state, []byte(`{"id":"forged"}`), owner); err == nil {
		t.Error("a forged answer was accepted")
	}
}
