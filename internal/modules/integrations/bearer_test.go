// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// A token is kept as a header carries it: a pasted "Bearer " goes, and
// what would break the header or is too long is refused.
func TestABearerTokenIsKeptAsAHeaderCarriesIt(t *testing.T) {
	for raw, want := range map[string]string{
		"xai-key":               "xai-key",
		"  Bearer xai-key \n":   "xai-key",
		"bearer  xai-key":       "xai-key",
		"":                      "",
		"eyJh.eyJz.c2ln-_~+/==": "eyJh.eyJz.c2ln-_~+/==",
	} {
		got, err := integrations.NormalizeBearer(raw)
		if err != nil || got != want {
			t.Errorf("%q: %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{"two words", "line\r\nX-Injected: 1", "ümlaut", strings.Repeat("a", 4097)} {
		_, err := integrations.NormalizeBearer(raw)
		if !errors.Is(err, integrations.ErrInvalidInput) {
			t.Errorf("%.20q: %v, want ErrInvalidInput", raw, err)
		}
	}
}
