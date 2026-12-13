// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

func clientOn(t *testing.T, h http.HandlerFunc) (*Client, string) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New(srv.Client()), srv.URL
}

// An answer larger than MaxAnswer is not read whole: the call fails as
// Google not answering as it should.
func TestALargeAnswerIsNotReadWhole(t *testing.T) {
	t.Parallel()
	c, base := clientOn(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte(" "), MaxAnswer+1))
	})
	var out struct{}
	if err := c.Send(t.Context(), "tok", http.MethodGet, base+"/m1", nil, &out); !errors.Is(err, google.ErrUnavailable) {
		t.Errorf("read: %v", err)
	}
}

// Each of Google's statuses is the module's error of its meaning: a
// revoked grant, a policy, a resource gone or there already, and a change
// it refused as malformed, which a reader takes as Google failing.
func TestGooglesStatusesAreTheModulesErrors(t *testing.T) {
	t.Parallel()
	for status, want := range map[int][]error{
		http.StatusUnauthorized: {google.ErrGrantRefused}, http.StatusForbidden: {google.ErrUnavailable, google.ErrPolicy},
		http.StatusNotFound: {google.ErrNotFound, google.ErrGone}, http.StatusConflict: {google.ErrConflict, google.ErrExists},
		http.StatusBadRequest: {google.ErrUnavailable}, http.StatusServiceUnavailable: {google.ErrUnavailable},
	} {
		c, base := clientOn(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":{"status":"INVALID_ARGUMENT","message":"bad"}}`))
		})
		err := c.Send(t.Context(), "tok", http.MethodGet, base, nil, nil)
		for _, w := range want {
			if !errors.Is(err, w) {
				t.Errorf("%d: %v, want %v", status, err, w)
			}
		}
	}
	c, base := clientOn(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadRequest) })
	if err := c.change(t.Context(), http.MethodPost, "tok", base, []byte("{}"), nil); !errors.Is(err, google.ErrInvalidInput) {
		t.Errorf("a change refused: %v", err)
	}
}
