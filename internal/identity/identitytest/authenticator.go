// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"slices"
	"strconv"
	"sync"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Authenticator is a fake identity.Authenticator with a trivial protocol:
// the options carry a challenge, and an answer made by [Answer] carries
// it back with a credential id and the user handle. A wrong challenge, an
// unknown credential or a foreign handle fails, as with real passkeys.
type Authenticator struct {
	mu   sync.Mutex
	next int
}

// Answer is what the fake browser sends back.
type Answer struct {
	Challenge    string `json:"challenge"`
	CredentialID []byte `json:"credentialId"`
	Handle       []byte `json:"handle"`
}

type options struct {
	Challenge string `json:"challenge"`
	Handle    []byte `json:"handle,omitempty"`
}

// Challenge reads the challenge from options the service returned.
func Challenge(raw []byte) string {
	var o options
	_ = json.Unmarshal(raw, &o)
	return o.Challenge
}

// Handle reads the user handle from registration options, as a browser
// gives it to the authenticator.
func Handle(raw []byte) []byte {
	var o options
	_ = json.Unmarshal(raw, &o)
	return o.Handle
}

// Encode returns the answer as the browser would send it.
func (a Answer) Encode() []byte {
	out, _ := json.Marshal(a)
	return out
}

func (f *Authenticator) challenge(handle []byte) (raw, state []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	c := "challenge-" + strconv.Itoa(f.next)
	raw, _ = json.Marshal(options{Challenge: c, Handle: handle})
	return raw, []byte(c)
}

// BeginRegistration implements identity.Authenticator.
func (f *Authenticator) BeginRegistration(u identity.User, _ []identity.Passkey) ([]byte, []byte, error) {
	options, state := f.challenge(u.Handle)
	return options, state, nil
}

// FinishRegistration implements identity.Authenticator.
func (f *Authenticator) FinishRegistration(u identity.User, existing []identity.Passkey, state, answer []byte) (identity.Credential, error) {
	a, err := decode(state, answer)
	if err != nil {
		return identity.Credential{}, err
	}
	if !bytes.Equal(a.Handle, u.Handle) {
		return identity.Credential{}, errors.New("fake: answer is for another account")
	}
	if slices.ContainsFunc(existing, func(p identity.Passkey) bool { return bytes.Equal(p.Credential.ID, a.CredentialID) }) {
		return identity.Credential{}, errors.New("fake: passkey registered already")
	}
	return identity.Credential{ID: a.CredentialID, Data: []byte(`{"publicKey":"fake"}`)}, nil
}

// BeginLogin implements identity.Authenticator.
func (f *Authenticator) BeginLogin(_ []identity.Passkey) ([]byte, []byte, error) {
	options, state := f.challenge(nil)
	return options, state, nil
}

// FinishLogin implements identity.Authenticator.
func (f *Authenticator) FinishLogin(state, answer []byte, owner identity.PasskeyOwner) (identity.User, identity.Credential, error) {
	a, err := decode(state, answer)
	if err != nil {
		return identity.User{}, identity.Credential{}, err
	}
	u, passkeys, err := owner(a.Handle)
	if err != nil {
		return identity.User{}, identity.Credential{}, err
	}
	i := slices.IndexFunc(passkeys, func(p identity.Passkey) bool { return bytes.Equal(p.Credential.ID, a.CredentialID) })
	if i < 0 {
		return identity.User{}, identity.Credential{}, errors.New("fake: unknown passkey")
	}
	return u, identity.Credential{ID: a.CredentialID, Data: []byte(`{"publicKey":"fake","used":true}`)}, nil
}

func decode(state, answer []byte) (Answer, error) {
	var a Answer
	if err := json.Unmarshal(answer, &a); err != nil {
		return Answer{}, err
	}
	if a.Challenge != string(state) {
		return Answer{}, errors.New("fake: wrong challenge")
	}
	return a, nil
}
