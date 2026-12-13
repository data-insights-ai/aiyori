// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package loadtest

import (
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"

	"github.com/data-insights-ai/aiyori/internal/identity/webauthn/webauthntest"
)

// state is what setup made, kept between runs in a file only its owner
// reads: the accounts with their passkeys and sessions, and the channels.
// It belongs to one stack; make dev-clean removes it with the stack's
// data.
type state struct {
	mu      sync.Mutex
	path    string
	Origin  string     `json:"origin"`
	Team    int        `json:"team"`
	Admin   *account   `json:"admin,omitempty"`
	People  []*account `json:"people"`
	Teams   []string   `json:"teams"`
	Company string     `json:"company"`
	// History is how many messages seedHistory wrote.
	History int `json:"history"`
}

// account is a person the load test signed up, with its software passkey.
type account struct {
	Email   string `json:"email"`
	ID      string `json:"id"`
	Session string `json:"session"`
	// Key is the passkey's private key (PKCS #8), Credential its id and
	// Handle the account's user handle, Count its signature counter.
	Key        []byte `json:"key"`
	Credential []byte `json:"credential"`
	Handle     []byte `json:"handle"`
	Count      uint32 `json:"count"`
	// Joined: the person is in its team's channel and the company's.
	Joined bool `json:"joined"`
}

func loadState(path, origin string, team int) (*state, error) {
	s := &state{path: path, Origin: origin, Team: team}
	data, err := os.ReadFile(path) //nolint:gosec // the operator names the file
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if s.Origin != origin || s.Team != team {
		return nil, fmt.Errorf("%s holds people of %s in teams of %d: delete it to start anew, or run with those", path, s.Origin, s.Team)
	}
	return s, nil
}

// save writes the state; it holds sessions and keys, so only its owner
// may read it.
func (s *state) save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := json.Marshal(s, jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// keyOf is the account's passkey.
func (a *account) keyOf(origin, rpID string) (*webauthntest.SoftKey, error) {
	parsed, err := x509.ParsePKCS8PrivateKey(a.Key)
	if err != nil {
		return nil, fmt.Errorf("%s: key: %w", a.Email, err)
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("%s: key: not ECDSA", a.Email)
	}
	return &webauthntest.SoftKey{Origin: origin, RPID: rpID, Key: key, ID: a.Credential, Handle: a.Handle, Count: a.Count}, nil
}

// keep stores the passkey into the account.
func (a *account) keep(k *webauthntest.SoftKey) error {
	der, err := x509.MarshalPKCS8PrivateKey(k.Key)
	if err != nil {
		return err
	}
	a.Key, a.Credential, a.Handle, a.Count = der, k.ID, k.Handle, k.Count
	return nil
}

// emailOf is the address of the i-th person: a reserved domain, so no
// mail could reach anyone (Aiyori sends none for an invitation).
func emailOf(i int) string { return fmt.Sprintf("load-%05d@example.org", i) }

// tokenOf is an invitation link's token, the part after "#".
func tokenOf(link string) (string, error) {
	if _, token, ok := strings.Cut(link, "#"); ok && token != "" {
		return token, nil
	}
	return "", fmt.Errorf("invitation link %q: no token after #", link)
}
