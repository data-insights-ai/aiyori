// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package giphy_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/gifs/internal/giphy"
)

// giphyServer stands for GIPHY's API and media host, and records what a
// search sent.
func giphyServer(t *testing.T, seen *http.Request) (*httptest.Server, *giphy.Giphy) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/gifs/search":
			*seen = *r
			_, _ = io.WriteString(w, `{"data":[{"id":"abc","title":"Dancing cat","images":{"fixed_height":{"width":"356","height":"200"}}}]}`)
		case "/media/abc/200.gif", "/media/abc/200_s.gif":
			_, _ = io.WriteString(w, "GIF89a"+r.URL.Path)
		case "/media/huge/200.gif":
			// Flushed first, so the answer goes chunked, without a length.
			_, _ = io.WriteString(w, "GIF89a")
			w.(http.Flusher).Flush()
			_, _ = w.Write(make([]byte, 8<<20))
		case "/media/html/200.gif":
			_, _ = io.WriteString(w, "<!DOCTYPE html><script>alert(1)</script>")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	roots := srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	return srv, giphy.New(egress.New(noHosts, egress.WithAnyAddress(), egress.WithRoots(roots)), giphy.WithHosts(srv.URL, srv.URL))
}

// A search sends the key, the text, a limit and a rating, and nothing
// that names who searches.
func TestAGiphySearchSendsTheTextAndNothingAboutTheCaller(t *testing.T) {
	var seen http.Request
	_, g := giphyServer(t, &seen)
	found, err := g.Search(t.Context(), "key-1", "dancing cat", 24)
	if err != nil || len(found) != 1 || found[0].ID != "abc" || found[0].Title != "Dancing cat" || found[0].Width != 356 || found[0].Height != 200 {
		t.Fatalf("found %+v, %v", found, err)
	}
	q := seen.URL.Query()
	if q.Get("api_key") != "key-1" || q.Get("q") != "dancing cat" || q.Get("limit") != "24" || q.Get("rating") != "g" || len(q) != 4 {
		t.Errorf("query %v", q)
	}
	if seen.Header.Get("Cookie") != "" || seen.Header.Get("Referer") != "" || seen.Header.Get("X-Forwarded-For") != "" ||
		!strings.HasPrefix(seen.Header.Get("User-Agent"), "Aiyori/") {
		t.Errorf("headers %v", seen.Header)
	}
}

func TestAGiphyImageMustBeAGif(t *testing.T) {
	var seen http.Request
	_, g := giphyServer(t, &seen)
	for still, want := range map[bool]string{false: "GIF89a/media/abc/200.gif", true: "GIF89a/media/abc/200_s.gif"} {
		f, err := g.Image(t.Context(), "abc", still)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(f.Body)
		_ = f.Body.Close()
		if string(got) != want || f.Length != int64(len(want)) {
			t.Errorf("still %v: %q, length %d", still, got, f.Length)
		}
	}
	if _, err := g.Image(t.Context(), "html", false); err == nil {
		t.Error("an HTML page passed as a GIF")
	}
	if _, err := g.Image(t.Context(), "missing", false); err == nil {
		t.Error("a missing GIF passed")
	}
}

// An answer over the cap without a length fails on reading, so the api
// ends the response broken instead of passing a cut GIF on as complete.
func TestAGiphyImageOverTheCapFailsWhileRead(t *testing.T) {
	var seen http.Request
	_, g := giphyServer(t, &seen)
	f, err := g.Image(t.Context(), "huge", false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Body.Close() }()
	if f.Length != 0 {
		t.Errorf("length %d of a chunked answer", f.Length)
	}
	if n, err := io.Copy(io.Discard, f.Body); err == nil {
		t.Errorf("read %d bytes without an error", n)
	}
}

// The real hosts are public: without a test's leave to reach loopback,
// the guard refuses a provider pointed inside.
func TestAGiphyPointedInsideIsRefused(t *testing.T) {
	var seen http.Request
	srv, _ := giphyServer(t, &seen)
	g := giphy.New(egress.New(noHosts), giphy.WithHosts(srv.URL, srv.URL))
	if _, err := g.Search(t.Context(), "key-1", "cat", 1); err == nil || strings.Contains(err.Error(), "key-1") {
		t.Errorf("search inside: %v (and the key must not show)", err)
	}
	if _, err := g.Image(t.Context(), "abc", false); err == nil {
		t.Error("image inside passed")
	}
}

// noHosts lists no internal host.
func noHosts(context.Context, string, int) (bool, error) { return false, nil }
