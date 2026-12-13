// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package importing

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
)

// A file is verified by its SHA-256 as the Skills extension lists it, a
// listing's size counts no negative size, and YAML's integers compare
// alike with JSON's numbers.
func TestTheChecksOfAListingHoldToWhatTheServerSends(t *testing.T) {
	if got := digestOf([]byte("abc")); got != "sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("digest %s", got)
	}
	if got := listedSize([]connectors.RemoteFile{{Size: 3}, {Size: -5}, {Size: 4}}); got != 7 {
		t.Errorf("size %d", got)
	}
	a, b := normalized(map[string]any{"n": 1}), normalized(map[string]any{"n": 1.0})
	if a.(map[string]any)["n"] != b.(map[string]any)["n"] {
		t.Errorf("normalized %v and %v", a, b)
	}
}
