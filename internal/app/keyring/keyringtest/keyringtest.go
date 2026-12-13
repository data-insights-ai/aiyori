// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package keyringtest makes the key pairs the tests of the roles' settings
// need, fresh for each test, so no key is kept in the repository.
package keyringtest

import (
	"crypto/ecdh"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"testing"
)

// X25519PEM is a new X25519 pair in PEM, as secrets.sh writes the AI keys'
// pair with openssl: the private key in PKCS #8, the public key in PKIX.
func X25519PEM(t testing.TB) (private, public string) {
	t.Helper()
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := x509.MarshalPKIXPublicKey(key.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pub}))
}
