// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package proxy_test

import (
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox/proxy"
)

// ownWorld is Aiyori's address (a TLS server on loopback, which stands
// for a private address here), another server inside, and a proxy whose
// dialers know Aiyori by localhost and the port.
type ownWorld struct {
	own, other *httptest.Server
	port       string
	proxy      *url.URL
	signer     proxy.Signer
}

func newOwnWorld(t *testing.T) ownWorld {
	t.Helper()
	w := ownWorld{signer: proxy.NewSigner([]byte("shared secret"))}
	w.own = httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(rw, "aiyori") }))
	t.Cleanup(w.own.Close)
	w.other = httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(rw, "inside") }))
	t.Cleanup(w.other.Close)
	_, w.port, _ = net.SplitHostPort(w.own.Listener.Addr().String())
	// The public dialer here reaches loopback, so only the refusal of
	// Aiyori's own addresses keeps a sandbox without a credential out.
	var direct net.Dialer
	public, own, err := proxy.Dialers("https://LocalHost:"+w.port, direct.DialContext, netip.MustParsePrefix("127.0.0.0/8"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(proxy.New(public, slog.New(slog.DiscardHandler)).AllowOwn(own, w.signer))
	t.Cleanup(srv.Close)
	w.proxy, _ = url.Parse(srv.URL)
	return w
}

// client goes through the proxy with credential as its user and password,
// none when empty.
func (w ownWorld) client(credential string) *http.Client {
	p := *w.proxy
	if user, password, ok := strings.Cut(credential, ":"); ok {
		p.User = url.UserPassword(user, password)
	}
	tr := w.own.Client().Transport.(*http.Transport).Clone()
	tr.Proxy = http.ProxyURL(&p)
	tr.TLSClientConfig.InsecureSkipVerify = true // the test servers' certificate names 127.0.0.1, not localhost
	return &http.Client{Transport: tr}
}

// reaches reports what u answered through c, or "" when refused.
func reaches(t *testing.T, c *http.Client, u string) string {
	t.Helper()
	resp, err := get(t, c, u)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return string(body)
}

// A run's verified credential reaches Aiyori's own address by its name
// and port, also where it resolves to a private address; another port,
// the address itself, the metadata service and a private address stay
// refused, the tunnel going through the own dialer.
func TestARunsCredentialReachesAiyorisOwnAddressAndNothingElseInside(t *testing.T) {
	w := newOwnWorld(t)
	_, otherPort, _ := net.SplitHostPort(w.other.Listener.Addr().String())
	c := w.client(w.signer.Credential(uuid.NewV7(), time.Now().Add(time.Minute)))
	if got := reaches(t, c, "https://localhost:"+w.port+"/api/v1/mcp"); got != "aiyori" {
		t.Errorf("its own address: %q", got)
	}
	for _, u := range []string{"https://localhost:" + otherPort, "https://127.0.0.1:" + w.port, "https://169.254.169.254/", "https://10.0.0.1/"} {
		if got := reaches(t, c, u); got != "" && got != http.StatusText(http.StatusForbidden)+"\n" {
			t.Errorf("%s: %q, want refused", u, got)
		}
	}
}

// Without a credential, with an expired or a forged one, a sandbox reaches
// nothing of Aiyori, by its name or its address.
func TestASandboxWithoutARunsCredentialCannotReachAiyori(t *testing.T) {
	w := newOwnWorld(t)
	forged := proxy.NewSigner([]byte("another secret")).Credential(uuid.NewV7(), time.Now().Add(time.Minute))
	expired := w.signer.Credential(uuid.NewV7(), time.Now().Add(-time.Second))
	for name, credential := range map[string]string{"none": "", "forged": forged, "expired": expired} {
		c := w.client(credential)
		for _, u := range []string{"https://localhost:" + w.port, "https://127.0.0.1:" + w.port} {
			if got := reaches(t, c, u); got == "aiyori" {
				t.Errorf("%s: %s reached Aiyori", name, u)
			}
		}
	}
}

func TestOnlyAnHTTPSNameIsAiyorisOwnAddress(t *testing.T) {
	for _, bad := range []string{"http://chat.example", "https://", "::"} {
		if _, _, err := proxy.Dialers(bad, nil, proxy.OwnRanges...); err == nil {
			t.Errorf("%q: accepted", bad)
		}
	}
	for _, good := range []string{"", "https://chat.example", "https://chat.example:8443", "https://203.0.113.7"} {
		if _, _, err := proxy.Dialers(good, nil, proxy.OwnRanges...); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
}
