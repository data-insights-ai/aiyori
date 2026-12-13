// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package limits

import (
	"slices"
	"testing"
	"time"

	"github.com/bds421/rho-kit/httpx/v2/middleware/stack"
)

// The uploads and downloads take their deadline, the
// idle time and their direction's minimum rate from the settings. What a
// route does with them, a client cut off once it stalls or falls below
// the rate and one above it kept, rho-kit's tests prove on a clock they
// move by hand.
func TestTransfersTakeTheirSettings(t *testing.T) {
	l := Transfer{Request: RequestTimeout, Deadline: 11 * time.Minute, Idle: 7 * time.Second, UploadMinRate: 1000, DownloadMinRate: 2000}
	var cfg stack.Config
	for _, option := range StackOptions(l, "/ws") {
		option(&cfg)
	}
	for _, routes := range []struct {
		patterns []string
		rate     int64
	}{{UploadRoutes, l.UploadMinRate}, {DownloadRoutes, l.DownloadMinRate}} {
		for _, pattern := range routes.patterns {
			i := slices.IndexFunc(cfg.StreamingRoutes, func(r stack.StreamingRoute) bool { return r.Pattern == pattern })
			if i < 0 {
				t.Errorf("%s does not stream", pattern)
				continue
			}
			if r := cfg.StreamingRoutes[i]; r.Timeout != l.Deadline || r.Idle != l.Idle || r.MinRate != routes.rate {
				t.Errorf("%s: %+v, want deadline %v, idle %v and %d B/s", pattern, r, l.Deadline, l.Idle, routes.rate)
			}
		}
	}
}
