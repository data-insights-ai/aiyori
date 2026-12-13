// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package page_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/web"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/web/page"
)

func allowNone(context.Context, string, int) (bool, error) { return false, nil }

// fetcher reads pages from a TLS test server through the assistants' web
// client, which here may reach loopback.
func fetcher(t *testing.T, h http.Handler) (*page.Fetcher, string) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	roots := srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	return page.NewFetcher(egress.New(allowNone, egress.WithAnyAddress(), egress.WithRoots(roots)).Web()), srv.URL
}

func TestAFetchReadsTextAndRefusesTheRest(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<title>T</title><p>" + strings.Repeat("a", page.MaxText+10) + "</p>"))
	})
	mux.HandleFunc("/image", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG"))
	})
	mux.HandleFunc("/gone", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusGone) })
	f, base := fetcher(t, mux)
	got, err := f.Fetch(t.Context(), base+"/page")
	if err != nil || got.Title != "T" || !got.Cut || len([]rune(got.Text)) != page.MaxText {
		t.Fatalf("page %q %v %v", got.Title, got.Cut, err)
	}
	if _, err := f.Fetch(t.Context(), base+"/image"); !errors.Is(err, web.ErrNotText) {
		t.Errorf("an image: %v", err)
	}
	var status web.ErrStatus
	if _, err := f.Fetch(t.Context(), base+"/gone"); !errors.As(err, &status) || status.Code != http.StatusGone {
		t.Errorf("a gone page: %v", err)
	}
}

// The guard refuses what is not public https, after DNS: loopback and
// the cloud's metadata address alike.
func TestAFetchReachesPublicHTTPSOnly(t *testing.T) {
	f := page.NewFetcher(egress.New(allowNone).Web())
	for _, raw := range []string{"https://127.0.0.1/", "https://169.254.169.254/latest/meta-data/", "http://example.com/", "https://[::1]/"} {
		if _, err := f.Fetch(t.Context(), raw); !errors.Is(err, web.ErrBlocked) {
			t.Errorf("%s: %v, want ErrBlocked", raw, err)
		}
	}
}
