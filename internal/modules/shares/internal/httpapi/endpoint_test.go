// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/shares"
	"github.com/data-insights-ai/aiyori/internal/modules/shares/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/shares/sharestest"
)

// Both signed routes refuse what does not carry their credential: an
// event of an unknown share and a code of none, members they do not know
// or not, and a body that is no JSON.
func TestTheEndpointVerifiesEachRoute(t *testing.T) {
	e := httpapi.Endpoint(shares.NewService(shares.Ports{Store: sharestest.NewStore()}))
	for path, body := range map[string]string{
		"/api/v1/channel-shares/events": `{"shareId":"0195f0a0-0000-7000-8000-000000000000","event":"{}","newer":1}`,
		"/api/v1/channel-shares/connect": `{"code":"omshare_x","url":"https://b.example.org","shareId":"0195f0a0-0000-7000-8000-000000000000",` +
			`"name":"Beta","protocolVersion":2,"newer":1}`,
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
		if err := e.Verify(r); !errors.Is(err, shares.ErrBadToken) {
			t.Errorf("%s: %v, want ErrBadToken", path, err)
		}
		r = httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(`not json`))
		if err := e.Verify(r); !errors.Is(err, shares.ErrInvalidInput) {
			t.Errorf("%s, not JSON: %v, want ErrInvalidInput", path, err)
		}
	}
}
