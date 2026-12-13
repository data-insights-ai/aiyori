// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webauthn_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity/webauthn/webauthntest"
)

func newSoftKey(t *testing.T, origin, rpID string) *webauthntest.SoftKey {
	t.Helper()
	key, err := webauthntest.New(origin, rpID)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// create and get answer options as the key does, failing the test on an error.
func create(t *testing.T, key *webauthntest.SoftKey, options []byte) []byte {
	t.Helper()
	answer, err := key.Create(options)
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

func get(t *testing.T, key *webauthntest.SoftKey, options []byte) []byte {
	t.Helper()
	answer, err := key.Get(options)
	if err != nil {
		t.Fatal(err)
	}
	return answer
}
