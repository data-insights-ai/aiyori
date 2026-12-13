// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package realtimetest has what the tests of the realtime node share.
package realtimetest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"testing"
)

// SigningKey is a new key for the realtime tokens, PEM-encoded as
// REALTIME_SIGNING_KEY holds it.
func SigningKey(t testing.TB) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}
