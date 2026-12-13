// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// peerRequest is a request on the internal port from the certificate of
// peer.
func peerRequest(t *testing.T, method, peer, path string) *http.Request {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, path, nil)
	u, _ := url.Parse(peer)
	r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{{URIs: []*url.URL{u}}}}
	return r
}

// A module's internal route answers the work role alone, and the work
// role reaches nothing else; web, which every browser request comes
// through, never reaches it.
func TestOnlyTheWorkRoleReachesTheModulesInternalRoutes(t *testing.T) {
	t.Parallel()
	web, _ := url.Parse("spiffe://aiyori/web")
	public := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	accepted := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
	route := internalRoute{pattern: "POST /internal/runs/{id}", handler: accepted}
	h := withInternal([]*url.URL{web}, public, []internalRoute{route})
	cases := []struct {
		peer, method, path string
		want               int
	}{
		{"spiffe://aiyori/web", http.MethodGet, "/api/v1/me", http.StatusTeapot},
		{"spiffe://aiyori/web", http.MethodPost, "/internal/runs/1", http.StatusForbidden},
		{workPeer, http.MethodPost, "/internal/runs/1", http.StatusAccepted},
		{workPeer, http.MethodGet, "/api/v1/me", http.StatusForbidden},
		{workPeer, http.MethodGet, "/internal/other", http.StatusNotFound},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, peerRequest(t, c.method, c.peer, c.path))
		if w.Code != c.want {
			t.Errorf("%s %s %s: %d, want %d", c.peer, c.method, c.path, w.Code, c.want)
		}
	}
}
