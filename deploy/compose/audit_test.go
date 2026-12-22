// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A rollback that restores the backup's database puts back the head that
// was kept for it, and keeps the newer one aside: against that one the
// restored chain, and so every later upgrade, would fail.
func TestDeployRollbackPutsTheAuditHeadBack(t *testing.T) {
	h := upgrade{running: "v0.9.3", upgradeEnv: stopping}.host(t)
	out, err := h.deploy(t, nil, "release", "v1.0.0")
	if err != nil {
		t.Fatalf("release: %v\n%s", err, out)
	}
	out, err = h.deploy(t, []string{"AUDIT_REFUSES=head-NEW"}, "rollback", h.backup)
	if err != nil {
		t.Fatalf("rollback: %v\n%s", err, out)
	}
	h.asBefore(t)
	if !strings.HasSuffix(auditCalls(t, h.root), "-anchor head-before\n") {
		t.Errorf("did not verify the restored chain against its head:\n%s", auditCalls(t, h.root))
	}
	aside, err := filepath.Glob(filepath.Join(h.compose, ".state", "audit-head.replaced-*"))
	if err != nil || len(aside) != 1 {
		t.Fatalf("kept the newer head aside in %v, %v", aside, err)
	}
	assertFile(t, aside[0], "head-NEW\n")
}

// A rollback whose chain does not verify keeps the release running, and
// says so and records it for AuditVerifyFailing.
func TestDeployRollbackNamesAnAuditChainThatFails(t *testing.T) {
	h := upgrade{running: "v0.9.3", upgradeEnv: running}.host(t)
	out, err := h.deploy(t, nil, "release", "v1.0.0")
	if err != nil {
		t.Fatalf("release: %v\n%s", err, out)
	}
	out, err = h.deploy(t, []string{"AUDIT_REFUSES=all"}, "rollback", h.backup)
	if err != nil || !strings.Contains(out, "its audit chain does not verify") {
		t.Errorf("rollback: %v\n%s", err, out)
	}
	assertFile(t, filepath.Join(h.compose, ".state", "audit-head"), "head-NEW\n")
	if got := readFile(t, filepath.Join(h.compose, ".state", "metrics", "audit.prom")); !strings.Contains(got, "\naiyori_audit_verify_failed 1\n") {
		t.Errorf("audit.prom:\n%s", got)
	}
}

// The kept head names entries the database lacks: only a database
// created after the head was kept, by the rollback of 0.5.0 or older or a
// restore by hand, explains that, and the chain is then verified from its
// start. In any other database the entries were removed: the audit fails,
// keeps the head, and never takes the failed run's output for one.
func TestDeployAuditTakesARestoreButNoTruncation(t *testing.T) {
	kept := time.Now().Add(-time.Hour)
	for name, c := range map[string]struct {
		created   time.Time
		refuses   string
		wantOK    bool
		wantAlert string
	}{
		"restored since":            {kept.Add(time.Minute), "head-kept", true, "0"},
		"truncated":                 {kept.Add(-time.Minute), "head-kept", false, "1"},
		"restored but broken":       {kept.Add(time.Minute), "all", false, "1"},
		"neither":                   {kept.Add(-time.Minute), "", true, "0"},
		"no answer when it was":     {time.Time{}, "head-kept", false, "1"},
		"restored, and it verifies": {kept.Add(time.Minute), "", true, "0"},
	} {
		t.Run(name, func(t *testing.T) {
			root, host := newHost(t, "NOW")
			head := filepath.Join(host, ".state", "audit-head")
			writeFile(t, head, "head-kept\n")
			if err := os.Chtimes(head, kept, kept); err != nil {
				t.Fatal(err)
			}
			h := upgradeHost{root: root, compose: host, env: hostEnv(releaseShims(t, "", nil))}
			created := "none"
			if !c.created.IsZero() {
				created = strconv.FormatInt(c.created.Unix(), 10)
			}
			out, err := h.deploy(t, []string{"AUDIT_REFUSES=" + c.refuses, "DB_CREATED=" + created}, "audit")
			if (err == nil) != c.wantOK {
				t.Fatalf("audit: %v, want success %v\n%s", err, c.wantOK, out)
			}
			want := map[bool]string{true: "head-NOW\n", false: "head-kept\n"}[c.wantOK]
			assertFile(t, head, want)
			aside, err := filepath.Glob(head + ".replaced-*")
			if err != nil || (len(aside) == 1) != (name == "restored since") {
				t.Errorf("heads aside: %v, %v", aside, err)
			}
			got := readFile(t, filepath.Join(host, ".state", "metrics", "audit.prom"))
			if !strings.Contains(got, "\naiyori_audit_verify_failed "+c.wantAlert+"\n") ||
				strings.Contains(got, "\naiyori_audit_verify_last_success_timestamp_seconds ") != c.wantOK {
				t.Errorf("audit.prom:\n%s", got)
			}
		})
	}
}
