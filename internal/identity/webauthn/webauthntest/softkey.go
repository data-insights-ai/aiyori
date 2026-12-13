// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package webauthntest is a software WebAuthn authenticator: it answers
// WebAuthn options with real attestation objects and ECDSA signatures, as
// a browser and a platform authenticator would. The webauthn tests run
// go-webauthn's full verification with it, and the load test
// (internal/loadtest) registers and signs in its people with it.
package webauthntest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json/v2"
	"fmt"

	"github.com/fxamacker/cbor/v2"
)

// SoftKey holds one credential of a relying party.
type SoftKey struct {
	// Origin is the page the answers claim to come from, RPID the relying
	// party they are for.
	Origin, RPID string
	Key          *ecdsa.PrivateKey
	// ID is the credential's id, Handle the account's user handle, which
	// Create learns from the options.
	ID, Handle []byte
	// Count is the signature counter; Get adds one before it signs.
	Count uint32
}

// New makes a key with a new credential of a random id.
func New(origin, rpID string) (*SoftKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	return &SoftKey{Origin: origin, RPID: rpID, Key: key, ID: id}, nil
}

var b64 = base64.RawURLEncoding

const (
	flagUserPresent  = 0x01
	flagUserVerified = 0x04
	flagAttested     = 0x40
)

func (s *SoftKey) clientData(kind, challenge string) ([]byte, error) {
	return json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": s.Origin, "crossOrigin": false})
}

func (s *SoftKey) authData(flags byte, attested []byte) []byte {
	rp := sha256.Sum256([]byte(s.RPID))
	out := append(rp[:], flags)
	out = binary.BigEndian.AppendUint32(out, s.Count)
	return append(out, attested...)
}

// Create answers registration options (PublicKeyCredentialCreationOptions
// in their JSON form) like navigator.credentials.create followed by
// PublicKeyCredential.toJSON.
func (s *SoftKey) Create(options []byte) ([]byte, error) {
	var o struct {
		Challenge string `json:"challenge"`
		User      struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	if err := json.Unmarshal(options, &o); err != nil {
		return nil, fmt.Errorf("webauthntest: options: %w", err)
	}
	handle, err := b64.DecodeString(o.User.ID)
	if err != nil {
		return nil, fmt.Errorf("webauthntest: user id: %w", err)
	}
	s.Handle = handle
	pub, err := s.Key.PublicKey.Bytes() // 0x04 || X || Y
	if err != nil {
		return nil, err
	}
	cose, err := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: pub[1:33], -3: pub[33:]})
	if err != nil {
		return nil, err
	}
	attested := make([]byte, 16) // AAGUID: none

	attested = binary.BigEndian.AppendUint16(attested, uint16(len(s.ID))) //nolint:gosec // an id is at most 1023 bytes (WebAuthn), ours 16
	attested = append(append(attested, s.ID...), cose...)
	attestation, err := cbor.Marshal(map[string]any{
		"fmt": "none", "attStmt": map[string]any{}, "authData": s.authData(flagUserPresent|flagUserVerified|flagAttested, attested),
	})
	if err != nil {
		return nil, err
	}
	clientData, err := s.clientData("webauthn.create", o.Challenge)
	if err != nil {
		return nil, err
	}
	return s.credential(map[string]any{
		"clientDataJSON":    b64.EncodeToString(clientData),
		"attestationObject": b64.EncodeToString(attestation),
		"transports":        []string{"internal"},
	})
}

// Get answers sign-in options like navigator.credentials.get.
func (s *SoftKey) Get(options []byte) ([]byte, error) {
	var o struct {
		Challenge string `json:"challenge"`
	}
	if err := json.Unmarshal(options, &o); err != nil {
		return nil, fmt.Errorf("webauthntest: options: %w", err)
	}
	s.Count++
	authData := s.authData(flagUserPresent|flagUserVerified, nil)
	clientData, err := s.clientData("webauthn.get", o.Challenge)
	if err != nil {
		return nil, err
	}
	clientHash := sha256.Sum256(clientData)
	digest := sha256.Sum256(append(authData, clientHash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, s.Key, digest[:])
	if err != nil {
		return nil, err
	}
	return s.credential(map[string]any{
		"clientDataJSON":    b64.EncodeToString(clientData),
		"authenticatorData": b64.EncodeToString(authData),
		"signature":         b64.EncodeToString(signature),
		"userHandle":        b64.EncodeToString(s.Handle),
	})
}

func (s *SoftKey) credential(response map[string]any) ([]byte, error) {
	return json.Marshal(map[string]any{
		"id": b64.EncodeToString(s.ID), "rawId": b64.EncodeToString(s.ID), "type": "public-key",
		"authenticatorAttachment": "platform", "response": response, "clientExtensionResults": map[string]any{},
	})
}
