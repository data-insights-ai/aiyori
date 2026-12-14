// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package export

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"hash"
	"io"
	"time"
	"uuid"
)

// The names of the manifest and its signature in an export.
const (
	ManifestName  = "manifest.json"
	SignatureName = "manifest.sig"
	// Format names this layout; a reader checks it.
	Format = "aiyori-legal-hold-export/1"
	// Algorithm is the signature's.
	Algorithm = "Ed25519"
)

// Manifest lists every file of an export with its SHA-256; the server
// signs its bytes as written (manifest.sig, 64 raw bytes).
type Manifest struct {
	Format    string    `json:"format"`
	HoldID    uuid.UUID `json:"holdId"`
	ExportID  uuid.UUID `json:"exportId"`
	CreatedAt time.Time `json:"createdAt"`
	KeyID     string    `json:"keyId"`
	Algorithm string    `json:"algorithm"`
	Files     []File    `json:"files"`
}

// File is one file of an export. Quarantined marks a file the malware
// scanner blocked, kept as evidence (quarantine/, QuarantineSuffix): open
// it only in an isolated environment.
type File struct {
	Path        string `json:"path"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
	Quarantined bool   `json:"quarantined,omitzero"`
}

// Signer signs exports with the server's Ed25519 key, which it derives
// from a secret it never stores (Core.SecretOf), so the same server signs
// with the same key and no key is kept anywhere.
type Signer struct{ key ed25519.PrivateKey }

// NewSigner derives the key from secret.
func NewSigner(secret string) Signer {
	seed := sha256.Sum256([]byte("aiyori holds export signing\x00" + secret))
	return Signer{key: ed25519.NewKeyFromSeed(seed[:])}
}

// Public is the key that verifies the signatures.
func (s Signer) Public() ed25519.PublicKey { return s.key.Public().(ed25519.PublicKey) }

// KeyID names the public key: the first 16 hex digits of its SHA-256.
func (s Signer) KeyID() string { return KeyIDOf(s.Public()) }

// KeyIDOf names a public key as KeyID does.
func KeyIDOf(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:8])
}

// PEM is the public key as a PEM block of its SubjectPublicKeyInfo, which
// openssl reads (openssl pkeyutl -verify -pubin -inkey key.pem -rawin).
func (s Signer) PEM() string {
	der, err := x509.MarshalPKIXPublicKey(s.Public())
	if err != nil {
		panic(err) // an Ed25519 key always marshals
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

// Sign signs b.
func (s Signer) Sign(b []byte) []byte { return ed25519.Sign(s.key, b) }

// hashed counts and hashes what is written to an entry.
type hashed struct {
	w    io.Writer
	h    hash.Hash
	size int64
}

func (x *hashed) Write(p []byte) (int, error) {
	n, err := x.w.Write(p)
	x.h.Write(p[:n])
	x.size += int64(n)
	return n, err
}
