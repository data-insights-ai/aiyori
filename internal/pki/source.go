// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pki

import (
	"crypto/tls"
	"crypto/x509"
)

// StaticSource is a certificate source that never rotates: a workload's
// certificate and its CAs held in memory, as the tests of the roles that
// take a netutil.CertificateSource build them.
type StaticSource struct {
	Cert tls.Certificate
	Pool *x509.CertPool
}

// ServerCertificate is the workload's certificate.
func (s StaticSource) ServerCertificate() (*tls.Certificate, error) { return &s.Cert, nil }

// ClientCertificate is the workload's certificate.
func (s StaticSource) ClientCertificate() (*tls.Certificate, error) { return &s.Cert, nil }

// CAs is the pool the workload trusts.
func (s StaticSource) CAs() (*x509.CertPool, error) { return s.Pool, nil }
