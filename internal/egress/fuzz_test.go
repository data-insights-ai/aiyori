// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egress_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// fuzzSecret and fuzzNow are what the corpus (testdata/fuzz) was signed
// with, so its genuine signatures verify.
const fuzzSecret = "omsec_fuzz-secret-of-the-corpus-only"

var fuzzNow = time.Unix(1767225600, 0)

// FuzzWebhookSignature verifies arbitrary signed requests as a receiver
// does. Its corpus is testdata/fuzz; go test -fuzz (make fuzz) explores
// further. No header panics Verify, and it takes only the signature
// Signed gives for the body at that time, within the replay window.
func FuzzWebhookSignature(f *testing.F) {
	f.Fuzz(func(t *testing.T, body []byte, timestamp, signature string) {
		if egress.Verify(fuzzSecret, body, timestamp, signature, fuzzNow) != nil {
			return
		}
		ts, err := strconv.ParseInt(timestamp, 10, 64)
		if err != nil {
			t.Fatalf("took the timestamp %q", timestamp)
		}
		at := time.Unix(ts, 0)
		if d := fuzzNow.Sub(at); d > egress.ReplayWindow || d < -egress.ReplayWindow {
			t.Fatalf("took the timestamp %q, %v from now", timestamp, d)
		}
		h, err := egress.Signed(fuzzSecret, body, func() time.Time { return at }, "d")
		if err != nil || !strings.EqualFold(h[egress.HeaderSignature], signature) {
			t.Fatalf("took %q for %q at %q, which is not Signed's %q", signature, body, timestamp, h[egress.HeaderSignature])
		}
	})
}
