// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package realtimetest_test

import (
	"crypto/x509"
	"encoding/pem"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/realtime/realtimetest"
)

func TestTheSigningKeyIsAPKCS8Key(t *testing.T) {
	block, _ := pem.Decode(realtimetest.SigningKey(t))
	if block == nil {
		t.Fatal("no PEM block")
	}
	if _, err := x509.ParsePKCS8PrivateKey(block.Bytes); err != nil {
		t.Fatal(err)
	}
}
