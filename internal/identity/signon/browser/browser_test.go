// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package browser_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/identity/signon/browser"
)

type exchange struct {
	w http.ResponseWriter
	r *http.Request
}

func (e exchange) ResponseWriter() http.ResponseWriter { return e.w }
func (e exchange) Request() *http.Request              { return e.r }

func TestOpenNeedsAnExchange(t *testing.T) {
	if _, _, err := browser.Open(context.Background(), nil); !errors.Is(err, browser.ErrNoExchange) {
		t.Fatalf("no browser: %v", err)
	}
	if _, _, err := browser.Open(context.Background(), "not an exchange"); !errors.Is(err, browser.ErrNoExchange) {
		t.Fatalf("another value: %v", err)
	}
	rec, req := httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	w, r, err := browser.Open(t.Context(), exchange{w: rec, r: req})
	if err != nil || w != rec || r.URL.Path != "/" {
		t.Fatalf("an exchange: %v, %v, %v", w, r, err)
	}
}
