// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egress_test

import (
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bds421/rho-kit/security/v2/netutil"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// The privileged client (an OpenID Connect provider's calls) reaches a
// listed host on loopback over http, nothing else inside, and refuses an
// answer over its bound.
func TestThePrivilegedClientFollowsAnAdminsIntegrationRules(t *testing.T) {
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("x", 1<<20))
	}))
	t.Cleanup(big.Close)

	if resp, err := get(t, egress.New(allow()).Privileged(), big.URL); !errors.Is(err, netutil.ErrEgressRefused) {
		if resp != nil {
			_ = resp.Body.Close()
		}
		t.Fatalf("an unlisted loopback host: %v, want ErrEgressRefused", err)
	}
	resp, err := get(t, egress.New(allow(hostOf(t, big.URL))).Privileged(), big.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if !errors.Is(err, netutil.ErrEgressResponseTooLarge) || len(body) != 256<<10 {
		t.Fatalf("read %d bytes: %v, want the bound and ErrEgressResponseTooLarge", len(body), err)
	}
}

func get(t *testing.T, client *http.Client, target string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	return client.Do(req)
}

// The meeting tools' client reaches no internal host, listed or not,
// whatever an admin allowed: the tools are public services.
func TestTheMeetingsClientNeverReachesInside(t *testing.T) {
	inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "{}")
	}))
	t.Cleanup(inside.Close)
	resp, err := get(t, egress.New(allow(hostOf(t, inside.URL))).Meetings(), inside.URL)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, netutil.ErrEgressRefused) {
		t.Fatalf("a listed loopback host: %v, want ErrEgressRefused", err)
	}
}

// The web push client reaches no internal host, listed or not, follows
// no redirect, and reads a push service's answer only to its bound.
func TestTheWebPushClientStaysWithThePushService(t *testing.T) {
	inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	t.Cleanup(inside.Close)
	resp, err := get(t, egress.New(allow(hostOf(t, inside.URL))).WebPush(), inside.URL)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, netutil.ErrEgressRefused) {
		t.Fatalf("a listed loopback host: %v, want ErrEgressRefused", err)
	}

	push := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, strings.Repeat("x", 1<<20))
	}))
	t.Cleanup(push.Close)
	roots := x509.NewCertPool()
	roots.AddCert(push.Certificate())
	client := egress.New(allow(), egress.WithAnyAddress(), egress.WithRoots(roots)).WebPush()
	if resp, err := get(t, client, push.URL+"/moved"); err == nil {
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusFound {
			t.Errorf("a redirect was followed to %d", resp.StatusCode)
		}
	}
	resp, err = get(t, client, push.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if body, err := io.ReadAll(resp.Body); !errors.Is(err, netutil.ErrEgressResponseTooLarge) || len(body) != 4<<10 {
		t.Fatalf("read %d bytes: %v, want the bound and ErrEgressResponseTooLarge", len(body), err)
	}
}
