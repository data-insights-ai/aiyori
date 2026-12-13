// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webauthn_test

import (
	"bytes"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/webauthn"
	"github.com/data-insights-ai/aiyori/internal/identity/webauthn/webauthntest"
)

func TestARealPasskeyRegistersAndSignsIn(t *testing.T) {
	a := newAuthenticator(t)
	key := newSoftKey(t, "https://chat.example", "chat.example")
	user := identity.User{ID: uuid.New(), Email: "ada@example.org", DisplayName: "Ada", Handle: bytes.Repeat([]byte{7}, 32)}

	options, state, err := a.BeginRegistration(user, nil)
	if err != nil {
		t.Fatal(err)
	}
	credential, err := a.FinishRegistration(user, nil, state, create(t, key, options))
	if err != nil {
		t.Fatalf("a valid registration was refused: %v", err)
	}
	if !bytes.Equal(credential.ID, key.ID) {
		t.Errorf("credential id %q, want %q", credential.ID, key.ID)
	}
	stored := []identity.Passkey{{ID: uuid.New(), UserID: user.ID, Credential: credential}}
	owner := func(handle []byte) (identity.User, []identity.Passkey, error) {
		if !bytes.Equal(handle, user.Handle) {
			return identity.User{}, nil, identity.ErrNotFound
		}
		return user, stored, nil
	}

	options, state, err = a.BeginLogin(nil)
	if err != nil {
		t.Fatal(err)
	}
	answer := get(t, key, options)
	signedIn, used, err := a.FinishLogin(state, answer, owner)
	if err != nil {
		t.Fatalf("a valid sign-in was refused: %v", err)
	}
	if signedIn.ID != user.ID || !bytes.Equal(used.ID, key.ID) {
		t.Errorf("signed in %v with %q", signedIn.ID, used.ID)
	}

	// The same answer for a new challenge is a replay.
	_, state, err = a.BeginLogin(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.FinishLogin(state, answer, owner); err == nil {
		t.Error("a replayed answer was accepted")
	}
}

func TestAnswersFromAnotherSiteAreRefused(t *testing.T) {
	a := newAuthenticator(t)
	user := identity.User{ID: uuid.New(), Email: "ada@example.org", DisplayName: "Ada", Handle: bytes.Repeat([]byte{7}, 32)}
	for name, key := range map[string]*webauthntest.SoftKey{
		"phishing origin":     newSoftKey(t, "https://chat-example.evil", "chat.example"),
		"other relying party": newSoftKey(t, "https://chat.example", "evil.example"),
	} {
		options, state, err := a.BeginRegistration(user, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.FinishRegistration(user, nil, state, create(t, key, options)); err == nil {
			t.Errorf("%s: registration accepted", name)
		}
	}
}

func TestAClonedKeyIsRefused(t *testing.T) {
	a := newAuthenticator(t)
	key := newSoftKey(t, "https://chat.example", "chat.example")
	user := identity.User{ID: uuid.New(), Email: "ada@example.org", DisplayName: "Ada", Handle: bytes.Repeat([]byte{7}, 32)}
	options, state, err := a.BeginRegistration(user, nil)
	if err != nil {
		t.Fatal(err)
	}
	credential, err := a.FinishRegistration(user, nil, state, create(t, key, options))
	if err != nil {
		t.Fatal(err)
	}
	stored := []identity.Passkey{{ID: uuid.New(), UserID: user.ID, Credential: credential}}
	owner := func([]byte) (identity.User, []identity.Passkey, error) { return user, stored, nil }

	key.Count = 5 // the original key signs in once
	options, state, _ = a.BeginLogin(nil)
	_, used, err := a.FinishLogin(state, get(t, key, options), owner)
	if err != nil {
		t.Fatal(err)
	}
	stored[0].Credential = used

	key.Count = 4 // a copy with the old counter: get adds one, giving 5 again
	options, state, _ = a.BeginLogin(nil)
	if _, _, err := a.FinishLogin(state, get(t, key, options), owner); !errors.Is(err, webauthn.ErrCloned) {
		t.Errorf("a counter that did not grow: %v, want ErrCloned", err)
	}
}

// A confirming sign-in lists the passkeys it takes (allowCredentials), and
// go-webauthn holds the answer to that list: a passkey outside it is
// refused even when its owner would verify.
func TestASignInWithAllowedPasskeysRefusesAnyOther(t *testing.T) {
	a := newAuthenticator(t)
	user := identity.User{ID: uuid.New(), Email: "ada@example.org", DisplayName: "Ada", Handle: bytes.Repeat([]byte{7}, 32)}
	var stored []identity.Passkey
	keys := make([]*webauthntest.SoftKey, 2)
	for i := range keys {
		keys[i] = newSoftKey(t, "https://chat.example", "chat.example")
		options, state, err := a.BeginRegistration(user, stored)
		if err != nil {
			t.Fatal(err)
		}
		credential, err := a.FinishRegistration(user, stored, state, create(t, keys[i], options))
		if err != nil {
			t.Fatal(err)
		}
		stored = append(stored, identity.Passkey{ID: uuid.New(), UserID: user.ID, Credential: credential})
	}
	owner := func([]byte) (identity.User, []identity.Passkey, error) { return user, stored, nil }

	options, state, err := a.BeginLogin(stored[:1])
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.FinishLogin(state, get(t, keys[1], options), owner); err == nil {
		t.Error("a passkey outside allowCredentials was accepted")
	}
	options, state, err = a.BeginLogin(stored[:1])
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.FinishLogin(state, get(t, keys[0], options), owner); err != nil {
		t.Errorf("the allowed passkey was refused: %v", err)
	}
}
