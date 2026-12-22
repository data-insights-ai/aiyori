// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package page_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/bds421/rho-kit/security/v2/netutil"

	"github.com/data-insights-ai/aiyori/internal/modules/previews"
	"github.com/data-insights-ai/aiyori/internal/modules/previews/internal/page"
)

// loopback lets the client reach a test server.
var loopback = netutil.WithEgressNetworks(netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128"))

func pageServer(t *testing.T, contentType, body string, status int) (*httptest.Server, *page.Fetcher) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("a preview sent credentials")
		}
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	roots := srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	return srv, page.New(netutil.NewEgressClient(loopback, netutil.WithEgressRootCAs(roots)))
}

// A page's head gives the preview, Open Graph before <title> and the
// description tag, as plain text cut to its bounds; nothing after the
// head is read.
func TestAPreviewReadsAPagesHead(t *testing.T) {
	page := `<!doctype html><html><head><title>Plain title</title>
<meta name="description" content="Plain description">
<meta property="og:title" content="  Open   Graph
title ">
<meta property="og:site_name" content="Example">
</head><body><meta property="og:description" content="in the body"></body></html>`
	srv, c := pageServer(t, "text/html; charset=utf-8", page, http.StatusOK)
	p, _, err := c.Fetch(t.Context(), srv.URL)
	if err != nil || p.Title != "Open Graph title" || p.Description != "Plain description" || p.SiteName != "Example" {
		t.Errorf("%+v, %v", p, err)
	}
	long := `<html><head><title>` + strings.Repeat("x", 400) + `</title></head></html>`
	srv, c = pageServer(t, "text/html", long, http.StatusOK)
	if p, _, err := c.Fetch(t.Context(), srv.URL); err != nil || len([]rune(p.Title)) != 300 || !strings.HasSuffix(p.Title, "…") {
		t.Errorf("long title %d characters, %v", len([]rune(p.Title)), err)
	}
}

// What has no preview is ErrNoPreview, so it is not tried again: another
// type, a page without title, a refused address; another answer than 2xx
// comes back with its status.
func TestWhatHasNoPreview(t *testing.T) {
	for name, tc := range map[string]struct {
		contentType, body string
		status            int
		noPreview         bool
	}{
		"json":     {"application/json", `{"title":"x"}`, http.StatusOK, true},
		"no title": {"text/html", `<html><head></head><body>x</body></html>`, http.StatusOK, true},
		"gone":     {"text/html", `<title>x</title>`, http.StatusNotFound, false},
		"down":     {"text/html", `<title>x</title>`, http.StatusBadGateway, false},
	} {
		srv, c := pageServer(t, tc.contentType, tc.body, tc.status)
		if _, status, err := c.Fetch(t.Context(), srv.URL); err == nil || errors.Is(err, previews.ErrNoPreview) != tc.noPreview || status != tc.status {
			t.Errorf("%s: %d, %v", name, status, err)
		}
	}
	srv, _ := pageServer(t, "text/html", `<title>inside</title>`, http.StatusOK)
	if _, _, err := page.New(netutil.NewEgressClient()).Fetch(t.Context(), srv.URL); !errors.Is(err, previews.ErrNoPreview) {
		t.Errorf("a loopback address: %v, want refused for good", err)
	}
	if _, _, err := page.New(netutil.NewEgressClient(loopback)).Fetch(t.Context(), "http://plain.example.org/"); !errors.Is(err, previews.ErrNoPreview) {
		t.Errorf("http: %v, want refused for good", err)
	}
}

// A page that is not in UTF-8 keeps its letters, whether its header, its
// meta tag or nothing names the encoding; a page in UTF-8 that names none
// is read as such.
func TestAPagesEncodingIsTheOneItNames(t *testing.T) {
	const latin, title = "Gr\xfc\xdfe aus K\xf6ln", "Grüße aus Köln"
	for name, tc := range map[string]struct{ contentType, body, want string }{
		"header":    {"text/html; charset=ISO-8859-1", "<head><title>" + latin + "</title></head>", title},
		"meta":      {"text/html", `<head><meta charset="windows-1252"><title>` + latin + "</title></head>", title},
		"unnamed":   {"text/html", "<head><title>" + latin + "</title></head>", title},
		"shift jis": {"text/html; charset=Shift_JIS", "<head><title>\x93\xfa\x96\x7b &amp; more</title></head>", "日本 & more"},
		"utf-8":     {"text/html", "<head><!--" + strings.Repeat("x", 2000) + "--><title>" + title + "</title></head>", title},
	} {
		srv, f := pageServer(t, tc.contentType, tc.body, http.StatusOK)
		p, _, err := f.Fetch(t.Context(), srv.URL)
		if err != nil || p.Title != tc.want {
			t.Errorf("%s: %q %v", name, p.Title, err)
		}
	}
}
