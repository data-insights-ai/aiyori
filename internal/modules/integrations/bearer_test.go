// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package integrations_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// A token is kept as a header carries it: a pasted "Bearer " goes, and
// what would break the header, is too long or is blank (only "" removes
// a token) is refused.
func TestABearerTokenIsKeptAsAHeaderCarriesIt(t *testing.T) {
	for raw, want := range map[string]string{
		"xai-key":               "xai-key",
		"  Bearer xai-key \n":   "xai-key",
		"bearer  xai-key":       "xai-key",
		"":                      "",
		"eyJh.eyJz.c2ln-_~+/==": "eyJh.eyJz.c2ln-_~+/==",
		"Bearer " + strings.Repeat("a", 4096) + " \n": strings.Repeat("a", 4096),
	} {
		got, err := integrations.NormalizeBearer(raw)
		if err != nil || got != want {
			t.Errorf("%q: %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{
		"two words", "line\r\nX-Injected: 1", "ümlaut", strings.Repeat("a", 4097), "Bearer " + strings.Repeat("a", 4097),
		"   ", "\t\n", "Bearer ", strings.Repeat(" ", 4113) + "a",
	} {
		_, err := integrations.NormalizeBearer(raw)
		if !errors.Is(err, integrations.ErrInvalidInput) {
			t.Errorf("%.20q: %v, want ErrInvalidInput", raw, err)
		}
	}
}
