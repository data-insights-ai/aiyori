// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pki_test

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/pki"
)

var now = time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)

func testPlan() pki.Plan {
	return pki.Plan{TrustDomain: "aiyori", Workloads: []pki.Workload{
		{Name: "api", DNS: []string{"api"}, Group: -1},
		{Name: "migrate", Group: -1},
	}}
}

func TestSyncIssuesVerifiableWorkloadCertificates(t *testing.T) {
	caDir, outDir := t.TempDir(), t.TempDir()
	ca, err := pki.LoadOrCreateAuthority(caDir, "aiyori", now)
	if err != nil {
		t.Fatal(err)
	}
	issued, err := ca.Sync(testPlan(), outDir, now)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(issued, []string{"api", "migrate"}) {
		t.Fatalf("issued %v, want api and migrate", issued)
	}

	api := loadPair(t, filepath.Join(outDir, "api"))
	if api.Subject.CommonName != "api" || api.URIs[0].String() != "spiffe://aiyori/api" {
		t.Errorf("api certificate names %q / %v", api.Subject.CommonName, api.URIs)
	}
	if !slices.Contains(api.ExtKeyUsage, x509.ExtKeyUsageServerAuth) {
		t.Error("api serves and needs server authentication")
	}
	migrate := loadPair(t, filepath.Join(outDir, "migrate"))
	if slices.Contains(migrate.ExtKeyUsage, x509.ExtKeyUsageServerAuth) {
		t.Error("migrate serves nothing and must not get server authentication")
	}
	if got := api.NotAfter.Sub(now); got > pki.LeafLifetime {
		t.Errorf("lifetime %v exceeds %v", got, pki.LeafLifetime)
	}

	info, err := os.Stat(filepath.Join(outDir, "api", pki.KeyFile))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm&0o007 != 0 {
		t.Errorf("key is readable by others: %v", perm)
	}
}

func TestSyncRenewsOnlyWhatIsDue(t *testing.T) {
	caDir, outDir := t.TempDir(), t.TempDir()
	ca, err := pki.LoadOrCreateAuthority(caDir, "aiyori", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ca.Sync(testPlan(), outDir, now); err != nil {
		t.Fatal(err)
	}

	again, err := ca.Sync(testPlan(), outDir, now.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Errorf("renewed %v a day later, want nothing", again)
	}

	due := now.Add(pki.LeafLifetime - pki.RenewBefore + time.Hour)
	renewed, err := ca.Sync(testPlan(), outDir, due)
	if err != nil {
		t.Fatal(err)
	}
	if len(renewed) != 2 {
		t.Errorf("renewed %v inside the renewal window, want both", renewed)
	}
}

func TestSyncRenewsWhenTheNamesChange(t *testing.T) {
	caDir, outDir := t.TempDir(), t.TempDir()
	ca, err := pki.LoadOrCreateAuthority(caDir, "aiyori", now)
	if err != nil {
		t.Fatal(err)
	}
	plan := testPlan()
	if _, err := ca.Sync(plan, outDir, now); err != nil {
		t.Fatal(err)
	}
	plan.Workloads[0].DNS = []string{"api", "api.internal"}
	renewed, err := ca.Sync(plan, outDir, now)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(renewed, []string{"api"}) {
		t.Errorf("renewed %v, want api", renewed)
	}
}

func TestLoadOrCreateAuthorityKeepsTheCA(t *testing.T) {
	dir := t.TempDir()
	first, err := pki.LoadOrCreateAuthority(dir, "aiyori", now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := pki.LoadOrCreateAuthority(dir, "aiyori", now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if string(first.CertificatePEM()) != string(second.CertificatePEM()) {
		t.Error("a second start replaced the CA")
	}
}

func TestLoadPlanRejectsBadPlans(t *testing.T) {
	cases := map[string]string{
		"unknown field": `{"trustDomain":"aiyori","workloads":[{"name":"api","group":1,"port":1}]}`,
		"duplicate":     `{"trustDomain":"aiyori","workloads":[{"name":"api"},{"name":"api"}]}`,
		"bad name":      `{"trustDomain":"aiyori","workloads":[{"name":"API"}]}`,
		"no workloads":  `{"trustDomain":"aiyori","workloads":[]}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "certs.json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := pki.LoadPlan(path); err == nil {
				t.Error("plan accepted")
			}
		})
	}
}

func TestTheComposePlanIsValid(t *testing.T) {
	if _, err := pki.LoadPlan("../../deploy/compose/certs.json"); err != nil {
		t.Fatal(err)
	}
}

// loadPair checks that the directory holds a matching key pair that
// verifies against its CA file, and returns the leaf certificate.
func loadPair(t *testing.T, dir string) *x509.Certificate {
	t.Helper()
	pair, err := tls.LoadX509KeyPair(filepath.Join(dir, pki.CertFile), filepath.Join(dir, pki.KeyFile))
	if err != nil {
		t.Fatal(err)
	}
	caPEM, err := os.ReadFile(filepath.Join(dir, pki.CAFile))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(caPEM)
	caCert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(caCert)
	leaf := pair.Leaf
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots: roots, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}); err != nil {
		t.Fatalf("certificate does not verify against its CA: %v", err)
	}
	return leaf
}
