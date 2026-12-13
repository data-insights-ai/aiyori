// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bds421/rho-kit/security/v2/netutil"

	"github.com/data-insights-ai/aiyori/internal/pki"
)

// writeIssued writes the workload's certificate and key of ca into dir
// and returns their TLS configuration.
func writeIssued(t *testing.T, ca *pki.Authority, w pki.Workload, dir string) netutil.TLSConfig {
	t.Helper()
	issued, err := ca.Issue(w, "aiyori", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c := netutil.TLSConfig{CACert: filepath.Join(dir, "ca.crt"), Cert: filepath.Join(dir, w.Name+".crt"), Key: filepath.Join(dir, w.Name+".key")}
	for path, content := range map[string][]byte{c.CACert: ca.CertificatePEM(), c.Cert: issued.CertPEM, c.Key: issued.KeyPEM} {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

// A workload presents its own certificate to PostgreSQL, or on a shared
// cluster the database's (DATABASE_TLS_CERT, DATABASE_TLS_KEY), never
// half of one.
func TestTheDatabaseGetsTheDatabasesCertificate(t *testing.T) {
	dir := t.TempDir()
	ca, err := pki.LoadOrCreateAuthority(t.TempDir(), "aiyori", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	internal := writeIssued(t, ca, pki.Workload{Name: "api"}, dir)
	database := writeIssued(t, ca, pki.Workload{Name: "database"}, dir)
	workload, err := netutil.NewFilesCertificateSource(internal)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workload.Close() })
	for _, tc := range []struct {
		cert, key, want string
	}{
		{"", "", "api"},
		{database.Cert, database.Key, "database"},
		{database.Cert, "", ""},
	} {
		t.Setenv("DATABASE_TLS_CERT", tc.cert)
		t.Setenv("DATABASE_TLS_KEY", tc.key)
		cert, release, err := databaseCertificate(workload, internal)
		if tc.want == "" {
			if err == nil {
				t.Errorf("%q without its key: no error", tc.cert)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		presented, err := cert()
		if err != nil {
			t.Fatal(err)
		}
		leaf, err := x509.ParseCertificate(presented.Certificate[0])
		if err != nil || leaf.Subject.CommonName != tc.want {
			t.Errorf("presented %v (%v), want %s", leaf.Subject, err, tc.want)
		}
		if err := release(); err != nil {
			t.Error(err)
		}
	}
}
