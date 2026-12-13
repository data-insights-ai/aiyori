// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"net/url"
	"slices"
	"time"
)

// LeafLifetime is how long a workload certificate is valid, and
// RenewBefore how long before its end it is replaced. Workloads reload
// their certificate from disk, so a renewal needs no restart. There is no
// revocation list: a copied workload key is usable until its certificate
// ends, so the lifetime is short (ADR 0004).
const (
	LeafLifetime = 30 * 24 * time.Hour
	RenewBefore  = 10 * 24 * time.Hour
)

// Workload is one identity in the system. Its certificate names it three
// ways: the common name (which PostgreSQL maps to a database login), the
// SPIFFE ID spiffe://<trust domain>/<name> (which the services check), and
// the DNS names under which it serves.
type Workload struct {
	Name string   `json:"name"`
	DNS  []string `json:"dns,omitempty"`
	// Group is the numeric group that may read the key; -1 keeps the
	// issuer's own group (tests and local runs without root).
	Group int `json:"group"`
}

// Serves reports whether the workload accepts connections, which needs a
// server certificate as well as a client one.
func (w Workload) Serves() bool { return len(w.DNS) > 0 }

// SPIFFEID is the workload's identity URI.
func (w Workload) SPIFFEID(trustDomain string) *url.URL {
	return &url.URL{Scheme: "spiffe", Host: trustDomain, Path: "/" + w.Name}
}

// Issued is a workload certificate and its private key in PEM.
type Issued struct {
	CertPEM []byte
	KeyPEM  []byte
}

// Issue signs a new certificate for w, valid from now for LeafLifetime.
func (a *Authority) Issue(w Workload, trustDomain string, now time.Time) (Issued, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Issued{}, fmt.Errorf("generate key for %s: %w", w.Name, err)
	}
	serial, err := newSerial()
	if err != nil {
		return Issued{}, err
	}
	usage := []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	if w.Serves() {
		usage = append(usage, x509.ExtKeyUsageServerAuth)
	}
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: w.Name},
		NotBefore:    now.Add(-time.Minute),
		NotAfter:     notAfter(now, a.cert.NotAfter),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  usage,
		DNSNames:     slices.Clone(w.DNS),
		URIs:         []*url.URL{w.SPIFFEID(trustDomain)},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, a.cert, key.Public(), a.key)
	if err != nil {
		return Issued{}, fmt.Errorf("sign certificate for %s: %w", w.Name, err)
	}
	keyPEM, err := encodeKey(key)
	if err != nil {
		return Issued{}, err
	}
	return Issued{
		CertPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		KeyPEM:  keyPEM,
	}, nil
}

// NeedsRenewal reports whether certPEM must be replaced: it does not parse,
// was not signed by this authority, names w differently, or ends within
// RenewBefore.
func (a *Authority) NeedsRenewal(certPEM []byte, w Workload, trustDomain string, now time.Time) bool {
	cert, err := parseCertificate(certPEM)
	if err != nil {
		return true
	}
	roots := x509.NewCertPool()
	roots.AddCert(a.cert)
	if _, err := cert.Verify(x509.VerifyOptions{
		Roots:       roots,
		CurrentTime: now,
		KeyUsages:   []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}); err != nil {
		return true
	}
	if cert.Subject.CommonName != w.Name || !slices.Equal(cert.DNSNames, w.DNS) {
		return true
	}
	if len(cert.URIs) != 1 || cert.URIs[0].String() != w.SPIFFEID(trustDomain).String() {
		return true
	}
	return cert.NotAfter.Sub(now) < RenewBefore
}

// notAfter is the end of a new leaf: LeafLifetime from now, but never past
// the CA's own end.
func notAfter(now, caEnd time.Time) time.Time {
	if end := now.Add(LeafLifetime); end.Before(caEnd) {
		return end
	}
	return caEnd
}
