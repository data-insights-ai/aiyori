// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package pki_test

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/pki"
)

// The CA rolls over by itself: the next CA is trusted first, signs only
// later, and the previous one stays trusted until it ends, so a leaf of
// either verifies at every step.
func TestTheCARollsOverBeforeItEnds(t *testing.T) {
	caDir, outDir := t.TempDir(), t.TempDir()
	sync := func(at time.Time) (*pki.Authority, []string) {
		t.Helper()
		ca, err := pki.LoadOrCreateAuthority(caDir, "aiyori", at)
		if err != nil {
			t.Fatal(err)
		}
		issued, err := ca.Sync(testPlan(), outDir, at)
		if err != nil {
			t.Fatal(err)
		}
		return ca, issued
	}
	first, _ := sync(now)
	ends := now.Add(pki.CALifetime)

	staged := ends.Add(-pki.RolloverBefore + time.Hour)
	sync(staged)
	if cas := trusted(t, outDir); len(cas) != 2 || !cas[0].Equal(signer(t, first)) {
		t.Fatalf("staged: %d CAs trusted, the old one signing %v", len(cas), cas[0].Equal(signer(t, first)))
	}
	promoted := ends.Add(-pki.PromoteBefore + time.Hour)
	sync(promoted.Add(-2 * time.Hour)) // a leaf of the old CA, renewed just before
	oldLeaf := leafIn(t, outDir)
	ca, issued := sync(promoted)
	if len(issued) != 2 || signer(t, ca).Equal(signer(t, first)) {
		t.Errorf("promoted: reissued %v, the old CA still signing", issued)
	}
	for _, leaf := range []*x509.Certificate{oldLeaf, leafIn(t, outDir)} {
		if !verifies(t, leaf, outDir, promoted) {
			t.Errorf("a leaf of %s does not verify after the promotion", leaf.Issuer)
		}
	}

	ca, _ = sync(ends.Add(time.Hour))
	if cas := trusted(t, outDir); len(cas) != 1 || !cas[0].Equal(signer(t, ca)) {
		t.Errorf("after the old CA ended %d CAs are trusted", len(cas))
	}
}

// A CA whose key is not its certificate's, or that ended without a next
// one, is refused, not used or replaced.
func TestABrokenOrEndedCAIsRefused(t *testing.T) {
	dir := t.TempDir()
	if _, err := pki.LoadOrCreateAuthority(dir, "aiyori", now); err != nil {
		t.Fatal(err)
	}
	if _, err := pki.LoadOrCreateAuthority(dir, "aiyori", now.Add(pki.CALifetime+time.Hour)); err == nil || !strings.Contains(err.Error(), "ended") {
		t.Errorf("an ended CA: %v", err)
	}
	other := t.TempDir()
	if _, err := pki.LoadOrCreateAuthority(other, "aiyori", now); err != nil {
		t.Fatal(err)
	}
	key, err := os.ReadFile(filepath.Join(other, "ca.key"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ca.key"), key, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := pki.LoadOrCreateAuthority(dir, "aiyori", now); err == nil {
		t.Error("a CA with another CA's key was used")
	}
}

func signer(t *testing.T, ca *pki.Authority) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode(ca.CertificatePEM())
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func trusted(t *testing.T, outDir string) []*x509.Certificate {
	t.Helper()
	rest, err := os.ReadFile(filepath.Join(outDir, "api", pki.CAFile))
	if err != nil {
		t.Fatal(err)
	}
	var cas []*x509.Certificate
	for block, rest := pem.Decode(rest); block != nil; block, rest = pem.Decode(rest) {
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		cas = append(cas, cert)
	}
	return cas
}

func leafIn(t *testing.T, outDir string) *x509.Certificate {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(outDir, "api", pki.CertFile))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(data)
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func verifies(t *testing.T, leaf *x509.Certificate, outDir string, at time.Time) bool {
	t.Helper()
	roots := x509.NewCertPool()
	for _, ca := range trusted(t, outDir) {
		roots.AddCert(ca)
	}
	_, err := leaf.Verify(x509.VerifyOptions{Roots: roots, CurrentTime: at, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}})
	return err == nil
}

// A promotion stopped after any of its steps finishes at the next start,
// with the next CA signing.
func TestAStoppedPromotionFinishes(t *testing.T) {
	staged := t.TempDir()
	ends := now.Add(pki.CALifetime)
	for _, at := range []time.Time{now, ends.Add(-pki.RolloverBefore + time.Hour)} {
		if _, err := pki.LoadOrCreateAuthority(staged, "aiyori", at); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(staged, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	oldCert, nextCert, nextKey := read("ca.crt"), read("next.crt"), read("next.key")
	// The files as each step of promote leaves them; nil deletes one.
	steps := []map[string][]byte{
		{"previous.crt": oldCert},
		{"previous.crt": oldCert, "ca.crt": nextCert},
		{"previous.crt": oldCert, "ca.crt": nextCert, "ca.key": nextKey},
		{"previous.crt": oldCert, "ca.crt": nextCert, "ca.key": nextKey, "next.crt": nil},
	}
	for i, files := range steps {
		dir := stoppedAt(t, staged, files)
		ca, err := pki.LoadOrCreateAuthority(dir, "aiyori", ends.Add(-pki.PromoteBefore+time.Hour))
		if err != nil {
			t.Errorf("stopped after step %d: %v", i+1, err)
			continue
		}
		if block, _ := pem.Decode(nextCert); !signer(t, ca).Equal(mustParse(t, block.Bytes)) {
			t.Errorf("stopped after step %d: the next CA does not sign", i+1)
		}
	}
}

func mustParse(t *testing.T, der []byte) *x509.Certificate {
	t.Helper()
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

// stoppedAt is a copy of the CA directory staged with files written over
// it; a nil file is deleted.
func stoppedAt(t *testing.T, staged string, files map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"ca.crt", "ca.key", "next.crt", "next.key"} {
		b, err := os.ReadFile(filepath.Join(staged, name))
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, name), b, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, b := range files {
		var err error
		if b == nil {
			err = os.Remove(filepath.Join(dir, name))
		} else {
			err = os.WriteFile(filepath.Join(dir, name), b, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
