// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egress_test

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// pictureServer answers each path as its handler says, over TLS, and a
// client that reaches it on loopback.
func pictureServer(t *testing.T, routes map[string]http.HandlerFunc) (*egress.Client, string) {
	t.Helper()
	mux := http.NewServeMux()
	for path, h := range routes {
		mux.HandleFunc(path, h)
	}
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	roots := srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	return egress.New(allow(), egress.WithAnyAddress(), egress.WithRoots(roots)), srv.URL
}

func TestAPictureIsAnImageWithinItsSize(t *testing.T) {
	img := pngBytes(t)
	serve := func(contentType string, body []byte) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", contentType)
			_, _ = w.Write(body)
		}
	}
	client, base := pictureServer(t, map[string]http.HandlerFunc{
		"/ok":       serve("image/png", img),
		"/html":     serve("text/html", []byte("<html>")),
		"/large":    serve("image/jpeg", bytes.Repeat([]byte{0xff}, 2<<20)),
		"/missing":  http.NotFound,
		"/redirect": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/ok", http.StatusFound) },
	})
	f, err := client.Picture(t.Context(), base+"/ok")
	if err != nil || f.ContentType != "image/png" {
		t.Fatalf("an image: %+v, %v", f, err)
	}
	// No redirect is followed: one could lead off Google's hosts.
	for path, want := range map[string]error{
		"/html": egress.ErrNotAPicture, "/large": egress.ErrNotAPicture, "/missing": egress.ErrNotAPicture, "/redirect": egress.ErrBlocked,
	} {
		if _, err := client.Picture(t.Context(), base+path+"?token=secret"); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", path, err, want)
		} else if strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: the error names the URL: %v", path, err)
		}
	}
}

func TestAPictureComesFromAPublicAddressOnly(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(pngBytes(t)) }))
	t.Cleanup(srv.Close)
	_, err := egress.New(allow(hostOf(t, srv.URL))).Picture(t.Context(), srv.URL+"/a?token=secret")
	if !errors.Is(err, egress.ErrBlocked) {
		t.Fatalf("loopback, even listed: %v, want ErrBlocked", err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Errorf("the error names the URL: %v", err)
	}
	if _, err := egress.New(allow(), egress.WithAnyAddress()).Picture(t.Context(), "http://pictures.example.org/a"); !errors.Is(err, egress.ErrBlocked) {
		t.Errorf("plain http: %v, want ErrBlocked", err)
	}
}
