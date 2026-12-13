// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package webauthn implements identity.Authenticator with go-webauthn:
// discoverable passkeys with user verification, so a person signs in
// without typing an address.
package webauthn

import (
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/go-webauthn/webauthn/protocol"
	gowebauthn "github.com/go-webauthn/webauthn/webauthn"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ErrCloned: the passkey's signature counter went backwards or stood still.
var ErrCloned = errors.New("webauthn: signature counter did not increase; the key may be cloned")

// Authenticator runs the WebAuthn ceremonies for one relying party (the
// host name people open Aiyori under).
type Authenticator struct {
	w *gowebauthn.WebAuthn
}

// New returns an Authenticator for the relying party rpID, accepting
// answers from origin only.
func New(rpID, origin string) (*Authenticator, error) {
	w, err := gowebauthn.New(&gowebauthn.Config{
		RPID:          rpID,
		RPDisplayName: "Aiyori",
		RPOrigins:     []string{origin},
	})
	if err != nil {
		return nil, fmt.Errorf("webauthn: %w", err)
	}
	return &Authenticator{w: w}, nil
}

// account is a person as go-webauthn sees them.
type account struct {
	user        identity.User
	credentials []gowebauthn.Credential
}

func (a account) WebAuthnID() []byte                           { return a.user.Handle }
func (a account) WebAuthnName() string                         { return a.user.Email }
func (a account) WebAuthnDisplayName() string                  { return a.user.DisplayName }
func (a account) WebAuthnCredentials() []gowebauthn.Credential { return a.credentials }

func newAccount(u identity.User, passkeys []identity.Passkey) (account, error) {
	credentials := make([]gowebauthn.Credential, len(passkeys))
	for i, p := range passkeys {
		if err := json.Unmarshal(p.Credential.Data, &credentials[i]); err != nil {
			return account{}, fmt.Errorf("webauthn: passkey %s: stored credential: %w", p.ID, err)
		}
	}
	return account{user: u, credentials: credentials}, nil
}

// BeginRegistration implements identity.Authenticator. It asks for a
// discoverable credential with user verification and excludes the
// person's existing passkeys, so one authenticator is not registered twice.
func (a *Authenticator) BeginRegistration(u identity.User, existing []identity.Passkey) ([]byte, []byte, error) {
	acc, err := newAccount(u, existing)
	if err != nil {
		return nil, nil, err
	}
	creation, session, err := a.w.BeginRegistration(acc,
		gowebauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		gowebauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationRequired,
		}),
		gowebauthn.WithExclusions(gowebauthn.Credentials(acc.credentials).CredentialDescriptors()),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("webauthn: registration options: %w", err)
	}
	return encode(creation.Response, session)
}

// FinishRegistration implements identity.Authenticator.
func (a *Authenticator) FinishRegistration(u identity.User, existing []identity.Passkey, state, answer []byte) (identity.Credential, error) {
	acc, err := newAccount(u, existing)
	if err != nil {
		return identity.Credential{}, err
	}
	var session gowebauthn.SessionData
	if err := json.Unmarshal(state, &session); err != nil {
		return identity.Credential{}, fmt.Errorf("webauthn: ceremony state: %w", err)
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(answer)
	if err != nil {
		return identity.Credential{}, fmt.Errorf("webauthn: answer: %w", err)
	}
	credential, err := a.w.CreateCredential(acc, session, parsed)
	if err != nil {
		return identity.Credential{}, fmt.Errorf("webauthn: verify: %w", err)
	}
	return toCredential(credential)
}

// BeginLogin implements identity.Authenticator. Allowed passkeys go into
// allowCredentials, which go-webauthn also holds the answer to.
func (a *Authenticator) BeginLogin(allowed []identity.Passkey) ([]byte, []byte, error) {
	opts := []gowebauthn.LoginOption{gowebauthn.WithUserVerification(protocol.VerificationRequired)}
	if len(allowed) > 0 {
		acc, err := newAccount(identity.User{}, allowed)
		if err != nil {
			return nil, nil, err
		}
		opts = append(opts, gowebauthn.WithAllowedCredentials(gowebauthn.Credentials(acc.credentials).CredentialDescriptors()))
	}
	assertion, session, err := a.w.BeginDiscoverableLogin(opts...)
	if err != nil {
		return nil, nil, fmt.Errorf("webauthn: sign-in options: %w", err)
	}
	return encode(assertion.Response, session)
}

// FinishLogin implements identity.Authenticator.
func (a *Authenticator) FinishLogin(state, answer []byte, owner identity.PasskeyOwner) (identity.User, identity.Credential, error) {
	var session gowebauthn.SessionData
	if err := json.Unmarshal(state, &session); err != nil {
		return identity.User{}, identity.Credential{}, fmt.Errorf("webauthn: ceremony state: %w", err)
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(answer)
	if err != nil {
		return identity.User{}, identity.Credential{}, fmt.Errorf("webauthn: answer: %w", err)
	}
	user, credential, err := a.w.ValidatePasskeyLogin(func(_, handle []byte) (gowebauthn.User, error) {
		u, passkeys, err := owner(handle)
		if err != nil {
			return nil, err
		}
		return newAccount(u, passkeys)
	}, session, parsed)
	if err != nil {
		return identity.User{}, identity.Credential{}, fmt.Errorf("webauthn: verify: %w", err)
	}
	acc, ok := user.(account)
	if !ok {
		return identity.User{}, identity.Credential{}, errors.New("webauthn: unexpected account type")
	}
	// A signature counter that did not grow means two devices hold the same
	// key: a cloned security key. Synced passkeys report 0 and never trip
	// this (docs/adr/0008-passkeys-and-server-side-sessions.md).
	if credential.Authenticator.CloneWarning {
		return identity.User{}, identity.Credential{}, ErrCloned
	}
	c, err := toCredential(credential)
	return acc.user, c, err
}

func encode(options any, session *gowebauthn.SessionData) ([]byte, []byte, error) {
	o, err := json.Marshal(options)
	if err != nil {
		return nil, nil, fmt.Errorf("webauthn: encode options: %w", err)
	}
	s, err := json.Marshal(session)
	if err != nil {
		return nil, nil, fmt.Errorf("webauthn: encode state: %w", err)
	}
	return o, s, nil
}

func toCredential(c *gowebauthn.Credential) (identity.Credential, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return identity.Credential{}, fmt.Errorf("webauthn: encode credential: %w", err)
	}
	return identity.Credential{ID: c.ID, Data: data}, nil
}
