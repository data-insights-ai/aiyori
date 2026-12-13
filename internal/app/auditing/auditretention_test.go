// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package auditing

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"strings"
	"testing"
	"time"

	kitauditlog "github.com/bds421/rho-kit/observability/v2/auditlog"
)

// cutKeys are a signing key pair as secrets.sh writes it, in PEM.
func cutKeys(t *testing.T) (kitauditlog.CutSigner, kitauditlog.CutVerifier) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := cutSigner(string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})))
	if err != nil {
		t.Fatal(err)
	}
	if der, err = x509.MarshalPKIXPublicKey(public); err != nil {
		t.Fatal(err)
	}
	verifier, err := cutVerifier(string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})))
	if err != nil {
		t.Fatal(err)
	}
	return signer, verifier
}

// field returns the value of the line "name value" in out.
func field(t *testing.T, out, name string) string {
	t.Helper()
	for line := range strings.Lines(out) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), name+" "); ok {
			return v
		}
	}
	t.Fatalf("no %s in %q", name, out)
	return ""
}

// A retention run removes the entries older than the period, and the
// chain then verifies from the sealed watermark against the head the
// operator kept and the cut audit-prune kept; a cut from another key or a
// tampered one removes nothing, and a removal no signed cut names fails.
func TestAuditRetentionRemovesTheOldestAndTheChainStillVerifies(t *testing.T) {
	t.Parallel()
	store := kitauditlog.NewMemoryStore()
	// A key without a name: a named one starts the chain with a rotation
	// marker written now, which would keep everything after it.
	log := kitauditlog.New(store, kitauditlog.WithChainKey(bytes.Repeat([]byte{5}, 32)), kitauditlog.WithCursorKey(bytes.Repeat([]byte{7}, 32)))
	recordAt(t, log, 3, time.Now().Add(-400*24*time.Hour))
	recordAt(t, log, 2, time.Time{})
	check := memoryCheck(store, log)
	var verified strings.Builder
	if err := verifyChain(t.Context(), check, "", &verified); err != nil {
		t.Fatal(err)
	}
	signer, verifier := cutKeys(t)
	check.cutKey = verifier
	kept := check.checks.(*memoryAudit)
	var cut strings.Builder
	if err := cutChain(t.Context(), check, signer, strings.TrimSpace(verified.String()), &cut); err != nil {
		t.Fatal(err)
	}
	text := field(t, cut.String(), "cut")

	_, otherVerifier := cutKeys(t)
	if err := pruneChain(t.Context(), store, kept, otherVerifier, testRetentionKey, text, time.Now(), &strings.Builder{}); err == nil {
		t.Error("a cut signed by another key was applied")
	}
	if err := pruneChain(t.Context(), store, kept, verifier, testRetentionKey, text, time.Now().Add(2*cutLifetime), &strings.Builder{}); err == nil {
		t.Error("an expired cut was applied")
	}
	var pruned strings.Builder
	if err := pruneChain(t.Context(), store, kept, verifier, testRetentionKey, text, time.Now(), &pruned); err != nil || pruned.String() != "removed 3\n" {
		t.Fatalf("audit-prune: %q, %v", pruned.String(), err)
	}

	recordAt(t, log, 1, time.Time{})
	var after strings.Builder
	if err := verifyChain(t.Context(), check, field(t, cut.String(), "head"), &after); err != nil {
		t.Fatalf("the chain does not verify from its watermark against the kept head: %v", err)
	}
	if !strings.HasPrefix(after.String(), "6:") {
		t.Errorf("head %q, want 6 entries counted from the first ever", after.String())
	}
	// Nothing is old enough any more.
	var again strings.Builder
	if err := cutChain(t.Context(), check, signer, strings.TrimSpace(after.String()), &again); err != nil || field(t, again.String(), "cut") != "none" {
		t.Errorf("second run: %q, %v", again.String(), err)
	}
	removalsWithoutACut(t, store, check)
}

// removalsWithoutACut: a removal whose watermark no cut audit-cut signed
// names shows.
func removalsWithoutACut(t *testing.T, store *kitauditlog.MemoryStore, check chainCheck) {
	t.Helper()
	check.checks = &memoryAudit{cuts: []string{"not a signed cut"}}
	if err := verifyChain(t.Context(), check, "", &strings.Builder{}); err == nil {
		t.Error("a removal without a signed cut verified")
	}
	// No cut kept passes only for the watermark the migration found.
	check.checks = &memoryAudit{}
	if err := verifyChain(t.Context(), check, "", &strings.Builder{}); err == nil {
		t.Error("a removal without a kept cut verified")
	}
	record, err := store.RetentionRecord(t.Context(), testRetentionKey)
	if err != nil {
		t.Fatal(err)
	}
	check.checks = &memoryAudit{uncut: [][]byte{record.Watermark}}
	if err := verifyChain(t.Context(), check, "", &strings.Builder{}); err != nil {
		t.Errorf("the record from before cuts were kept: %v", err)
	}
}

// A run without the operator's anchor is refused, so removing the newest
// entries cannot hide behind a retention run.
func TestAuditCutNeedsTheAnchor(t *testing.T) {
	t.Parallel()
	if err := Cut(nil, nil, nil, &strings.Builder{}); err == nil || !strings.Contains(err.Error(), "-anchor") {
		t.Errorf("audit-cut without -anchor: %v", err)
	}
	if _, err := cutSigner("not a key"); err == nil {
		t.Error("a signing key that is no PEM was accepted")
	}
	if _, err := cutVerifier("not a key"); err == nil {
		t.Error("a verifying key that is no PEM was accepted")
	}
}
