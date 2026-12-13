// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"net/http"
	"net/url"
	"slices"
)

// requirePeer lets a request through only when the TLS client certificate,
// which rho-kit's server already verified against the internal CA, names
// one of the allowed workloads. A valid certificate of another workload
// (say, migrate) is refused: holding a certificate is not permission.
func requirePeer(allowed []*url.URL, next http.Handler) http.Handler {
	ids := make([]string, len(allowed))
	for i, id := range allowed {
		ids[i] = id.String()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !peerAllowed(r, ids) {
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func peerAllowed(r *http.Request, ids []string) bool {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return false
	}
	return slices.ContainsFunc(r.TLS.PeerCertificates[0].URIs, func(u *url.URL) bool {
		return slices.Contains(ids, u.String())
	})
}
