// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrationstest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"strconv"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// Zeros is a random source of nothing but zero bytes: a harness built
// WithRandom(Zeros{}) issues every integration the signing secret
// ZeroSaltSecret, so a test pins a signature.
type Zeros struct{}

// Read fills p with zeros.
func (Zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// ZeroSaltSecret is the signing secret of a salt of zeros under testKey,
// the same in every run.
var ZeroSaltSecret = egress.SecretOf(testKey, make([]byte, 16))

// PinnedHeaders checks that r carries exactly the headers receivers parse
// today (ADR 0033, the contract's SignatureHeader): the content type, the
// delivery's id, the Unix seconds at, `sha256=` and the hex HMAC-SHA256 of
// `<timestamp>.<body>` under secret, and the bearer token when one is set.
func PinnedHeaders(t testing.TB, r egress.Request, secret, delivery string, at int64, bearer string) {
	t.Helper()
	ts := strconv.FormatInt(at, 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "." + string(r.Body)))
	want := map[string]string{
		"Content-Type":       "application/json",
		"X-Aiyori-Delivery":  delivery,
		"X-Aiyori-Timestamp": ts,
		"X-Aiyori-Signature": "sha256=" + hex.EncodeToString(mac.Sum(nil)),
	}
	if bearer != "" {
		want["Authorization"] = "Bearer " + bearer
	}
	if !maps.Equal(r.Headers, want) {
		t.Errorf("headers\n got %v\nwant %v", r.Headers, want)
	}
}
