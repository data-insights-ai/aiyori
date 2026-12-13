// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package egresstest

import (
	"context"
	"crypto/x509"
	"net/http/httptest"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// To is an egress client that reaches srv, a TLS test server on loopback,
// and trusts its certificate; no host is listed.
func To(srv *httptest.Server) *egress.Client {
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	return egress.New(func(context.Context, string, int) (bool, error) { return false, nil }, egress.WithAnyAddress(), egress.WithRoots(pool))
}
