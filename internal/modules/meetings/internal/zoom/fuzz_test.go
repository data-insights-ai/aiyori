// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package zoom

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// fuzzSecret and fuzzNow are what the corpus (testdata/fuzz) was signed
// with, so its genuine signatures verify.
const fuzzSecret = "zoom-secret-of-the-corpus-only"

var fuzzNow = time.Unix(1767225600, 0)

// FuzzZoomEvent verifies and reads arbitrary Zoom webhook events. Its
// corpus is testdata/fuzz; go test -fuzz (make fuzz) explores further.
// No event panics Verify or Event, and Verify takes only Zoom's signature
// of the body at a time within the replay window.
func FuzzZoomEvent(f *testing.F) {
	var c Client
	f.Fuzz(func(t *testing.T, body []byte, timestamp, signature string) {
		_, _ = c.Event(fuzzSecret, body)
		h := http.Header{}
		h.Set(TimestampHeader, timestamp)
		h.Set(SignatureHeader, signature)
		if c.Verify(fuzzSecret, meetings.SignedEvent{Header: h, Body: body}, fuzzNow) != nil {
			return
		}
		if want := "v0=" + sign(fuzzSecret, "v0:"+h.Get(TimestampHeader)+":"+string(body)); signature != want {
			t.Fatalf("took %q for %q at %q, want %q", signature, body, timestamp, want)
		}
		ts, err := strconv.ParseInt(timestamp, 10, 64)
		if ts > 1e12 {
			ts /= 1000
		}
		if d := fuzzNow.Sub(time.Unix(ts, 0)); err != nil || d > replayWindow || d < -replayWindow {
			t.Fatalf("took the timestamp %q", timestamp)
		}
	})
}
