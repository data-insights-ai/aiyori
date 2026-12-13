// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func peer(id string) *tls.ConnectionState {
	u, err := url.Parse(id)
	if err != nil {
		panic(err)
	}
	return &tls.ConnectionState{PeerCertificates: []*x509.Certificate{{URIs: []*url.URL{u}}}}
}

func TestOnlyAllowedPeersReachTheAPI(t *testing.T) {
	t.Parallel()
	web, _ := url.Parse("spiffe://aiyori/web")
	handler := requirePeer([]*url.URL{web}, testRoutes(t, "v1.2.3"))

	cases := map[string]struct {
		tls  *tls.ConnectionState
		want int
	}{
		"the web proxy":         {peer("spiffe://aiyori/web"), http.StatusOK},
		"another workload":      {peer("spiffe://aiyori/migrate"), http.StatusForbidden},
		"another trust domain":  {peer("spiffe://elsewhere/web"), http.StatusForbidden},
		"no client certificate": {nil, http.StatusForbidden},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/health", nil)
			req.TLS = c.tls
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != c.want {
				t.Errorf("status %d, want %d", rec.Code, c.want)
			}
		})
	}
}

func TestHealthReportsTheVersion(t *testing.T) {
	t.Parallel()
	for version, want := range map[string]string{"v1.2.3": "v1.2.3", "": "dev"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/health", nil)
		rec := httptest.NewRecorder()
		testRoutes(t, version).ServeHTTP(rec, req)

		var body struct {
			Status  string `json:"status"`
			Version string `json:"version"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Status != "ok" || body.Version != want {
			t.Errorf("version %q: got %+v, want ok and %q", version, body, want)
		}
	}
}
