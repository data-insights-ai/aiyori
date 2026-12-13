// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/pki"
)

func issue(t *testing.T, ca *pki.Authority, w pki.Workload) tls.Certificate {
	t.Helper()
	issued, err := ca.Issue(w, "aiyori", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cert, err := tls.X509KeyPair(issued.CertPEM, issued.KeyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

// The internal port admits Prometheus and the role's own health check; a
// certificate of another workload of the same CA, web's, is refused.
func TestInternalPortAdmitsOnlyTheMonitorAndItself(t *testing.T) {
	t.Parallel()
	ca, err := pki.LoadOrCreateAuthority(t.TempDir(), "aiyori", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cas := x509.NewCertPool()
	cas.AppendCertsFromPEM(ca.CertificatePEM())
	api := pki.Workload{Name: "api", DNS: []string{"api"}}
	server, err := internalTLS(pki.StaticSource{Cert: issue(t, ca, api), Pool: cas}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		client   pki.Workload
		admitted bool
	}{
		{pki.Workload{Name: "monitor"}, true},
		{api, true},
		{pki.Workload{Name: "web"}, false},
		{pki.Workload{Name: "migrate"}, false},
	} {
		client := &tls.Config{RootCAs: cas, ServerName: "api", Certificates: []tls.Certificate{issue(t, ca, tc.client)}, MinVersion: tls.VersionTLS13}
		if err := handshake(t, server, client); (err == nil) != tc.admitted {
			t.Errorf("%s: handshake error %v, admitted want %v", tc.client.Name, err, tc.admitted)
		}
	}
}

// On a shared platform the internal port also admits the platform's
// Prometheus by the platform's CA, and only it: that CA vouches for no
// identity of the instance's own, and the instance's CA not for the
// platform's Prometheus.
func TestInternalPortAdmitsThePlatformsMonitorByItsCA(t *testing.T) {
	t.Parallel()
	ca, err := pki.LoadOrCreateAuthority(t.TempDir(), "aiyori", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	platform, err := pki.LoadOrCreateAuthority(t.TempDir(), "aiyori-platform", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cas := x509.NewCertPool()
	cas.AppendCertsFromPEM(ca.CertificatePEM())
	block, _ := pem.Decode(platform.CertificatePEM())
	platformCA, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	api := pki.Workload{Name: "api", DNS: []string{"api"}}
	server, err := internalTLS(pki.StaticSource{Cert: issue(t, ca, api), Pool: cas}, []*x509.Certificate{platformCA})
	if err != nil {
		t.Fatal(err)
	}
	forge := func(a *pki.Authority, w pki.Workload, domain string) tls.Certificate {
		issued, err := a.Issue(w, domain, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		cert, err := tls.X509KeyPair(issued.CertPEM, issued.KeyPEM)
		if err != nil {
			t.Fatal(err)
		}
		return cert
	}
	for _, tc := range []struct {
		name     string
		cert     tls.Certificate
		admitted bool
	}{
		{"the platform's monitor", forge(platform, pki.Workload{Name: "monitor"}, "aiyori-platform"), true},
		{"the instance's monitor", issue(t, ca, pki.Workload{Name: "monitor"}), true},
		{"the platform's CA as the instance's api", forge(platform, api, "aiyori"), false},
		{"the platform's CA as the instance's monitor", forge(platform, pki.Workload{Name: "monitor"}, "aiyori"), false},
		{"the instance's CA as the platform's monitor", forge(ca, pki.Workload{Name: "monitor"}, "aiyori-platform"), false},
	} {
		client := &tls.Config{RootCAs: cas, ServerName: "api", Certificates: []tls.Certificate{tc.cert}, MinVersion: tls.VersionTLS13}
		if err := handshake(t, server, client); (err == nil) != tc.admitted {
			t.Errorf("%s: handshake error %v, admitted want %v", tc.name, err, tc.admitted)
		}
	}
}

// handshake runs both sides over a pipe and returns the server's verdict;
// in TLS 1.3 the client learns of a refused certificate only on its first
// read, so the server's error is the one that counts.
func handshake(t *testing.T, server, client *tls.Config) error {
	t.Helper()
	a, b := net.Pipe()
	defer func() { _ = a.Close(); _ = b.Close() }()
	clientDone := make(chan struct{})
	go func() {
		defer close(clientDone)
		c := tls.Client(b, client)
		if c.HandshakeContext(t.Context()) == nil {
			// Read, so the server's alert of a limits.Refusal gets through the pipe.
			_, _ = c.Read(make([]byte, 1))
		}
	}()
	err := tls.Server(a, server).HandshakeContext(t.Context())
	// Closing the pipe, not the TLS connections, ends the client at once: a
	// TLS close would wait for the other side to read its alert.
	_ = a.Close()
	_ = b.Close()
	<-clientDone
	return err
}
