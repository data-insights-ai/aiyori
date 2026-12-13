// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package proxy_test

import (
	"bufio"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox/proxy"
)

// through returns a client whose requests go through the proxy p.
func through(t *testing.T, p *proxy.Proxy) (*http.Client, string) {
	t.Helper()
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u)}}, u.Host
}

// The guard refuses every address that is not public, by name and by
// literal, for a tunnel and for a plain request alike.
func TestTheProxyRefusesWhatIsNotPublic(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "inside") }))
	t.Cleanup(target.Close)
	client, proxy := through(t, proxy.New(nil, slog.New(slog.DiscardHandler)))
	for _, u := range []string{target.URL, "http://169.254.169.254/latest/meta-data/", "http://10.0.0.1/", "http://localhost/", "http://[fd00:ec2::254]/"} {
		resp, err := get(t, client, u)
		if err != nil {
			t.Fatalf("%s: %v", u, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: status %d", u, resp.StatusCode)
		}
	}
	var d net.Dialer
	conn, err := d.DialContext(t.Context(), "tcp", proxy)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	host := strings.TrimPrefix(target.URL, "http://")
	_, _ = io.WriteString(conn, "CONNECT "+host+" HTTP/1.1\r\nHost: "+host+"\r\n\r\n")
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("CONNECT %s: %d", host, resp.StatusCode)
	}
}

// What the dialer lets through is tunneled and forwarded.
func TestTheProxyTunnelsAndForwardsWhatItMayReach(t *testing.T) {
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "public") }))
	t.Cleanup(target.Close)
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, r.URL.Path) }))
	t.Cleanup(plain.Close)
	var direct net.Dialer
	_, proxy := through(t, proxy.New(direct.DialContext, slog.New(slog.DiscardHandler)))
	u, _ := url.Parse("http://" + proxy)
	tr := target.Client().Transport.(*http.Transport).Clone()
	tr.Proxy = http.ProxyURL(u)
	client := &http.Client{Transport: tr}
	for want, at := range map[string]string{"public": target.URL, "/path": plain.URL + "/path"} {
		resp, err := get(t, client, at)
		if err != nil {
			t.Fatalf("%s: %v", at, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if string(body) != want {
			t.Errorf("%s: %q", at, body)
		}
	}
}

func get(t *testing.T, c *http.Client, u string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}
