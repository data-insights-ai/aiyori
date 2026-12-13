// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package limits

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// A module's operation gets the body limit its fragment states, at any
// value of its path parameters; a streaming one has its deadline.
func TestTheContractsRouteNeedsReachTheStack(t *testing.T) {
	routes := Routes()
	if len(routes.limits) == 0 || len(routes.streams) == 0 {
		t.Fatal("no module operation states x-body-limit or x-stream")
	}
	param := regexp.MustCompile(`\{[^}]+\}`)
	for pattern, want := range routes.limits {
		method, path, _ := strings.Cut(pattern, " ")
		r := httptest.NewRequestWithContext(t.Context(), method, param.ReplaceAllString(path, "0193a5d0-0000-7000-8000-000000000001"), nil)
		if got := BodyLimitOf(r); got != want {
			t.Errorf("%s: %d, want %d", pattern, got, want)
		}
	}
	for _, s := range routes.streams {
		if s.timeout <= RequestTimeout {
			t.Errorf("%s streams within %v, no longer than an ordinary request", s.pattern, s.timeout)
		}
	}
}
