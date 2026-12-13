// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package searxng_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/web/searxng"
)

func TestSearXNGAnswersWithinItsBounds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" || r.URL.Query().Get("format") != "json" || r.URL.Query().Get("q") != "go" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"results":[{"url":"javascript:alert(1)","title":"x"},` +
			`{"url":"https://go.dev","title":"Go","content":"` + strings.Repeat("s", 600) + `"}]}`))
	}))
	t.Cleanup(srv.Close)
	s, err := searxng.New(srv.URL, egress.New(none, egress.WithAnyAddress()))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Search(t.Context(), "go")
	if err != nil || len(got.Results) != 1 || got.Results[0].URL != "https://go.dev" || len([]rune(got.Results[0].Snippet)) != 501 {
		t.Fatalf("results %+v, %v", got, err)
	}
	for _, bad := range []string{"ftp://x", "https://user:pw@x", "x"} {
		if _, err := searxng.New(bad, egress.New(none)); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if none, err := searxng.New("", nil); none != nil || err != nil {
		t.Error("an empty URL configures a backend")
	}
}

func none(context.Context, string, int) (bool, error) { return false, nil }

// The backend is reached through the egress guard: a redirect, which
// could lead the search elsewhere, is not followed.
func TestSearXNGFollowsNoRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	s, err := searxng.New(srv.URL, egress.New(none, egress.WithAnyAddress()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Search(t.Context(), "go"); err == nil || errors.Is(err, context.Canceled) {
		t.Errorf("a redirect: %v", err)
	}
}
