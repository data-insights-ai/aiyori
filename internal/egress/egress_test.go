// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egress_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// allow lists exactly the given host:port entries.
func allow(entries ...string) egress.AllowedHost {
	return func(_ context.Context, host string, port int) (bool, error) {
		return slices.Contains(entries, net.JoinHostPort(host, strconv.Itoa(port))), nil
	}
}

func hostOf(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.Host
}

func send(t *testing.T, c *egress.Client, target string, internal bool) (egress.Response, error) {
	t.Helper()
	return c.Send(t.Context(), egress.Request{
		URL: target, Body: []byte(`{}`), Headers: map[string]string{"X-Aiyori-Signature": "sha256=x", "Authorization": "Bearer x"}, Internal: internal,
	})
}

func okServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"text":"ok"}`) }))
	t.Cleanup(srv.Close)
	return srv
}

func TestOnlyAnInternalRequestReachesAListedHost(t *testing.T) {
	srv := okServer(t)
	listed := egress.New(allow(hostOf(t, srv.URL)))
	if _, err := send(t, egress.New(allow()), srv.URL, true); !errors.Is(err, egress.ErrBlocked) {
		t.Errorf("not listed: %v, want ErrBlocked", err)
	}
	if _, err := send(t, listed, srv.URL, false); !errors.Is(err, egress.ErrBlocked) {
		t.Errorf("listed, but not an admin's integration: %v, want ErrBlocked", err)
	}
	resp, err := send(t, listed, srv.URL, true)
	if err != nil || resp.Status != 200 || string(resp.Body) != `{"text":"ok"}` {
		t.Errorf("listed and internal: %+v, %v", resp, err)
	}
	u, _ := url.Parse(srv.URL)
	other := egress.New(allow(net.JoinHostPort(u.Hostname(), "1")))
	if _, err := send(t, other, srv.URL, true); !errors.Is(err, egress.ErrBlocked) {
		t.Errorf("another port of a listed host: %v, want ErrBlocked", err)
	}
}

func TestPlainHTTPGoesOnlyToAListedHost(t *testing.T) {
	if _, err := send(t, egress.New(allow(), egress.WithAnyAddress()), "http://hooks.example.org/x", false); !errors.Is(err, egress.ErrBlocked) {
		t.Errorf("http to a public host: %v, want ErrBlocked", err)
	}
}

// A name is judged by the address it resolves to at the connection, not
// by how it looks: "localhost" passes no URL check but is refused here,
// and so would be any name rebound to a private address.
func TestANameIsJudgedByTheAddressItResolvesTo(t *testing.T) {
	srv := okServer(t)
	u, _ := url.Parse(srv.URL)
	u.Host = "localhost:" + u.Port()
	if _, err := send(t, egress.New(allow(hostOf(t, srv.URL))), u.String(), true); !errors.Is(err, egress.ErrBlocked) {
		t.Errorf("localhost: %v, want ErrBlocked", err)
	}
}

func redirectTo(t *testing.T, target string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestARedirectPassesTheGuardAgainAndLosesTheSignature(t *testing.T) {
	var gotSignature string
	target := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotSignature = r.Header.Get("X-Aiyori-Signature") + r.Header.Get("Authorization")
	}))
	defer target.Close()
	u, _ := url.Parse(target.URL)
	u.Host = "localhost:" + u.Port()
	redirect := redirectTo(t, u.String())
	if _, err := send(t, egress.New(allow(hostOf(t, redirect.URL))), redirect.URL, true); !errors.Is(err, egress.ErrBlocked) {
		t.Errorf("a redirect to a host not listed: %v, want ErrBlocked", err)
	}
	both := egress.New(allow(hostOf(t, redirect.URL), u.Host))
	resp, err := send(t, both, redirect.URL, true)
	if err != nil || resp.Status != 200 || gotSignature != "" {
		t.Errorf("redirect to another listed host: %+v, %v, signature %q", resp, err, gotSignature)
	}

	// The public client drops it on a redirect to another host too.
	gotSignature = "unset"
	other := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		gotSignature = r.Header.Get("X-Aiyori-Signature") + r.Header.Get("Authorization")
	}))
	defer other.Close()
	hop := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer hop.Close()
	roots := hop.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	public := egress.New(allow(), egress.WithAnyAddress(), egress.WithRoots(roots))
	if resp, err := send(t, public, hop.URL, false); err != nil || resp.Status != 200 || gotSignature != "" {
		t.Errorf("public redirect to another host: %+v, %v, signature %q", resp, err, gotSignature)
	}
}

// A public host cannot send a call on inside: only the admin's own URL
// may lead to a listed host.
func TestARedirectFromAHostNotListedIntoAListedOneIsRefused(t *testing.T) {
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "inside") }))
	defer target.Close()
	redirect := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	roots := target.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	// The redirecting server stands for a public host: the guard lets it
	// through, the allowlist does not name it; both speak https.
	c := egress.New(allow(hostOf(t, target.URL)), egress.WithAnyAddress(), egress.WithRoots(roots))
	if resp, err := send(t, c, target.URL, true); err != nil || string(resp.Body) != "inside" {
		t.Fatalf("the listed host itself: %+v, %v", resp, err)
	}
	if _, err := send(t, c, redirect.URL, true); !errors.Is(err, egress.ErrBlocked) || !strings.Contains(err.Error(), "into a listed host") {
		t.Errorf("into a listed host: %v, want ErrBlocked", err)
	}
}

func TestARedirectNeverLowersTheScheme(t *testing.T) {
	plain := okServer(t)
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL, http.StatusTemporaryRedirect)
	}))
	defer secure.Close()
	roots := secure.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	c := egress.New(allow(hostOf(t, secure.URL), hostOf(t, plain.URL)), egress.WithRoots(roots))
	if _, err := send(t, c, secure.URL, true); !errors.Is(err, egress.ErrBlocked) {
		t.Errorf("https to http: %v, want ErrBlocked", err)
	}
}

func TestAnAnswerIsReadUpToItsLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, egress.MaxAnswer+100))
	}))
	defer srv.Close()
	resp, err := send(t, egress.New(allow(hostOf(t, srv.URL))), srv.URL, true)
	if err != nil || len(resp.Body) != egress.MaxAnswer {
		t.Errorf("read %d, %v", len(resp.Body), err)
	}
}

// Files come over the public client only: the allowlist is for an
// admin's integrations, not for whoever holds a webhook's token.
func TestAFetchedFileIsTypedFromItsBytesAndNeverComesFromInside(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n0000")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(png)
	}))
	defer srv.Close()
	roots := srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	f, err := egress.New(allow(), egress.WithAnyAddress(), egress.WithRoots(roots)).Fetch(t.Context(), srv.URL+"/shots/chart.png?sig=1")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Body.Close() //nolint:errcheck // read-only
	body, _ := io.ReadAll(f.Body)
	if f.Name != "chart.png" || f.ContentType != "image/png" || string(body) != string(png) {
		t.Errorf("file %s %s %q", f.Name, f.ContentType, body)
	}
	listed := egress.New(allow(hostOf(t, srv.URL)), egress.WithRoots(roots))
	if _, err := listed.Fetch(t.Context(), srv.URL); !errors.Is(err, egress.ErrBlocked) {
		t.Errorf("a listed host: %v, want ErrBlocked", err)
	}
}

// A listed host may send a call on to a public one, but that public host
// cannot send it back inside: each hop is judged by the one before it.
func TestAPublicHopBetweenListedHostsCannotLeadInside(t *testing.T) {
	inside := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "inside") }))
	defer inside.Close()
	public := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, inside.URL, http.StatusTemporaryRedirect)
	}))
	defer public.Close()
	listed := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, public.URL, http.StatusTemporaryRedirect)
	}))
	defer listed.Close()
	roots := inside.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	c := egress.New(allow(hostOf(t, listed.URL), hostOf(t, inside.URL)), egress.WithAnyAddress(), egress.WithRoots(roots))
	if _, err := send(t, c, listed.URL, true); !errors.Is(err, egress.ErrBlocked) || !strings.Contains(err.Error(), "into a listed host") {
		t.Errorf("listed → public → listed: %v, want ErrBlocked", err)
	}
}

// The speech-to-text client reaches a listed host over http, where a
// service of one's own runs, and nothing on a private network besides;
// it follows no redirect, which would carry the recording elsewhere.
func TestTheTranscriptionClientReachesAListedHostAndFollowsNoRedirect(t *testing.T) {
	srv := okServer(t)
	moved := httptest.NewServer(http.RedirectHandler(srv.URL, http.StatusTemporaryRedirect))
	t.Cleanup(moved.Close)
	post := func(c *http.Client, target string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, target, strings.NewReader("audio"))
		if err != nil {
			t.Fatal(err)
		}
		return c.Do(req)
	}
	if resp, err := post(egress.New(allow()).Transcriptions(time.Second), srv.URL); err == nil {
		_ = resp.Body.Close()
		t.Error("an unlisted host on a private network was reached")
	} else if !errors.Is(egress.Blocked(err), egress.ErrBlocked) {
		t.Errorf("not listed: %v, want ErrBlocked", err)
	}
	listed := egress.New(allow(hostOf(t, srv.URL), hostOf(t, moved.URL))).Transcriptions(time.Second)
	resp, err := post(listed, srv.URL)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("listed: %v, %v", resp, err)
	}
	_ = resp.Body.Close()
	if resp, err := post(listed, moved.URL); err == nil {
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusTemporaryRedirect {
			t.Errorf("a redirect was followed: %d", resp.StatusCode)
		}
	}
}

// The malware scanner's dialer reaches a listed host on a private
// network, with or without TLS, and no unlisted one; without TLS it
// refuses even a host the guard would let through, as plain http.
func TestTheScannerDialerReachesOnlyAListedHostInside(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	host, portText, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portText)
	for _, secure := range []bool{false, true} {
		_, err := egress.New(allow()).Scanner()(t.Context(), secure, host, port)
		if !errors.Is(err, egress.ErrBlocked) {
			t.Errorf("secure %v, not listed: %v, want ErrBlocked", secure, err)
		}
		conn, err := egress.New(allow(ln.Addr().String())).Scanner()(t.Context(), secure, host, port)
		if err != nil {
			t.Fatalf("secure %v, listed: %v", secure, err)
		}
		_ = conn.Close()
	}
	_, err = egress.New(allow(), egress.WithAnyAddress()).Scanner()(t.Context(), false, host, port)
	if !errors.Is(err, egress.ErrBlocked) {
		t.Errorf("plain to a host the guard admits but nobody listed: %v, want ErrBlocked", err)
	}
}
