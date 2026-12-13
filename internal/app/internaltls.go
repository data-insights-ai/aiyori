// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/url"
	"slices"

	apphttp "github.com/bds421/rho-kit/app/http/v2"
	kitapp "github.com/bds421/rho-kit/app/v2"
	"github.com/bds421/rho-kit/security/v2/netutil"
)

// monitorWorkload is the name Prometheus's certificate carries
// (deploy/compose/certs.json).
const monitorWorkload = "monitor"

// platformMonitor is the SPIFFE ID of the platform's Prometheus, which
// scrapes every instance of a shared platform with a certificate of its
// own CA (ADR 0034).
const platformMonitor = "spiffe://aiyori-platform/monitor"

// internalTLS is the internal port's TLS (health, readiness, metrics,
// SLOs): mutual TLS with the workload's reloaded certificate that admits
// only Prometheus and the role's own health check, which presents the
// role's certificate. The port listens beyond loopback, so every other
// holder of a certificate of the internal CA (web on edge, migrate on db)
// could reach it; holding a certificate is not permission (ADR 0004).
// With monitors (MONITOR_CA_CERT, an instance on a shared platform) it
// also admits the platform's Prometheus: a certificate of that CA with
// platformMonitor's ID and no other, so the platform's CA vouches for
// nothing of the instance's own.
func internalTLS(certificates netutil.CertificateSource, monitorCAs []*x509.Certificate) (*tls.Config, error) {
	own, err := certificates.ServerCertificate()
	if err != nil {
		return nil, fmt.Errorf("internal port certificate: %w", err)
	}
	leaf, err := x509.ParseCertificate(own.Certificate[0])
	if err != nil {
		return nil, fmt.Errorf("internal port certificate: %w", err)
	}
	if len(leaf.URIs) != 1 || leaf.URIs[0].Scheme != "spiffe" {
		return nil, errors.New("internal port: the workload certificate names no single SPIFFE ID")
	}
	self := leaf.URIs[0]
	monitor := url.URL{Scheme: "spiffe", Host: self.Host, Path: "/" + monitorWorkload}
	admitted := []string{self.String(), monitor.String()}
	var monitors *x509.CertPool
	if len(monitorCAs) > 0 {
		monitors = x509.NewCertPool()
		for _, c := range monitorCAs {
			monitors.AddCert(c)
		}
	}
	cfg := netutil.ReloadingServerTLS(advertising{certificates, monitorCAs})
	// The chain is verified here, against the CA that may vouch for the
	// identity the certificate claims: the internal CA for this workload
	// and its Prometheus, the platform's for the platform's Prometheus.
	cfg.ClientAuth = tls.RequireAnyClientCert
	cfg.VerifyConnection = func(cs tls.ConnectionState) error {
		internalCAs, err := certificates.CAs()
		if err != nil {
			return err
		}
		if verifiedAs(cs.PeerCertificates, internalCAs, admitted...) || monitors != nil && verifiedAs(cs.PeerCertificates, monitors, platformMonitor) {
			return nil
		}
		return errors.New("internal port: client is neither this workload nor the monitor")
	}
	return cfg, nil
}

// advertising is the workload's certificates with the platform's monitor
// CAs among the CAs the handshake names, so the platform's Prometheus
// offers its certificate (a TLS client sends one only for a CA named);
// VerifyConnection decides which CA may vouch for what.
type advertising struct {
	netutil.CertificateSource
	extra []*x509.Certificate
}

func (a advertising) CAs() (*x509.CertPool, error) {
	pool, err := a.CertificateSource.CAs()
	if err != nil || len(a.extra) == 0 {
		return pool, err
	}
	pool = pool.Clone()
	for _, c := range a.extra {
		pool.AddCert(c)
	}
	return pool, nil
}

// verifiedAs: the peer's chain verifies against roots for client
// authentication, and its certificate carries one of the SPIFFE IDs.
func verifiedAs(peer []*x509.Certificate, roots *x509.CertPool, ids ...string) bool {
	if len(peer) == 0 || !slices.ContainsFunc(peer[0].URIs, func(u *url.URL) bool { return slices.Contains(ids, u.String()) }) {
		return false
	}
	intermediates := x509.NewCertPool()
	for _, c := range peer[1:] {
		intermediates.AddCert(c)
	}
	_, err := peer[0].Verify(x509.VerifyOptions{Roots: roots, Intermediates: intermediates, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
	return err == nil
}

// httpServer is the HTTP module of both roles: the certificate reloads,
// and the internal port may leave loopback (INTERNAL_HOST) as it admits
// only Prometheus and the health check (internal); more adds a role's own.
func httpServer(internal *tls.Config, more ...apphttp.Option) kitapp.Module {
	return apphttp.Module(append([]apphttp.Option{
		apphttp.WithReloadingTLS(netutil.WithReloadInterval(certificateReload)), apphttp.WithInternalNonLoopback(), apphttp.WithInternalTLS(internal),
	}, more...)...)
}
