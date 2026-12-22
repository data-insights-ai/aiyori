// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bds421/rho-kit/observability/v2/auditlog"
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
	out, err = h.deploy(t, []string{"AUDIT_REFUSES=7:NEW:ab01:1"}, "rollback", h.backup)
	if err != nil {
		t.Fatalf("rollback: %v\n%s", err, out)
	}
	h.asBefore(t)
	if !strings.HasSuffix(auditCalls(t, h.root), "-anchor 7:before:ab01:1\n") {
		t.Errorf("did not verify the restored chain against its head:\n%s", auditCalls(t, h.root))
	}
	aside, err := filepath.Glob(filepath.Join(h.compose, ".state", "audit-head.replaced-*"))
	if err != nil || len(aside) != 1 {
		t.Fatalf("kept the newer head aside in %v, %v", aside, err)
	}
	assertFile(t, aside[0], "7:NEW:ab01:1\n")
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
	assertFile(t, filepath.Join(h.compose, ".state", "audit-head"), "7:NEW:ab01:1\n")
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
		"restored since":            {kept.Add(time.Minute), "7:kept:ab01:1", true, "0"},
		"truncated":                 {kept.Add(-time.Minute), "7:kept:ab01:1", false, "1"},
		"restored but broken":       {kept.Add(time.Minute), "all", false, "1"},
		"neither":                   {kept.Add(-time.Minute), "", true, "0"},
		"no answer when it was":     {time.Time{}, "7:kept:ab01:1", false, "1"},
		"restored, and it verifies": {kept.Add(time.Minute), "", true, "0"},
	} {
		t.Run(name, func(t *testing.T) {
			root, host := newHost(t, "NOW")
			head := filepath.Join(host, ".state", "audit-head")
			writeFile(t, head, "7:kept:ab01:1\n")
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
			want := map[bool]string{true: "7:NOW:ab01:1\n", false: "7:kept:ab01:1\n"}[c.wantOK]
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

// A head goes from audit-verify's output, the state and a backup into the
// next check's argument: only what audit-verify prints for one is taken,
// and the head kept before stays.
func TestDeployAuditTakesOnlyAHead(t *testing.T) {
	const hostile = "7:NEW:ab01:1\" -retention=1"
	for name, c := range map[string]struct{ prints, kept, want string }{
		"printed":           {hostile, "7:kept:ab01:1\n", "audit-verify printed no head"},
		"printed on a line": {"7:NEW:ab01:1\nversion: v9.9.9", "7:kept:ab01:1\n", "audit-verify printed no head"},
		"kept":              {"", hostile + "\n", "holds no audit head"},
		"kept in two lines": {"", "7:kept:ab01:1\n7:kept:ab01:1\n", "holds no audit head"},
	} {
		t.Run(name, func(t *testing.T) {
			h := upgrade{running: "v0.9.3", upgradeEnv: running}.host(t)
			head := filepath.Join(h.compose, ".state", "audit-head")
			writeFile(t, head, c.kept)
			out, err := h.deploy(t, []string{"AUDIT_PRINTS=" + c.prints}, "audit")
			if err == nil || !strings.Contains(out, c.want) {
				t.Errorf("%v, want %q\n%s", err, c.want, out)
			}
			assertFile(t, head, c.kept)
		})
	}
	h := restoreHost(t, false)
	backup := takenOn(t, "v1.0.0")
	writeFile(t, filepath.Join(backup, "audit-head"), hostile+"\n")
	out, err := h.deploy(t, nil, "restore", backup, "v1.0.0")
	if err == nil || !strings.Contains(out, "holds no audit head") || strings.Contains(composeCalls(t, h.root), "DROP DATABASE") {
		t.Errorf("restored a backup with a foreign head: %v\n%s", err, out)
	}
}

// is_audit_head takes every head audit-verify prints, as the kit writes
// them, and nothing around one.
func TestIsAuditHeadReadsWhatTheKitWrites(t *testing.T) {
	is := func(value string) bool {
		return exec.CommandContext(t.Context(), "sh", "-c", `. ../upgrade.sh; is_audit_head "$1"`, "sh", value).Run() == nil
	}
	mac := bytes.Repeat([]byte{0xa9}, 32)
	for _, h := range []auditlog.Head{
		{},
		{HMAC: mac, Events: 1, KeyID: "1", At: time.UnixMicro(1793340000000123)},
		{HMAC: mac, Events: 1234567, KeyID: "2026-12_b", At: time.UnixMicro(1793340000000123)},
		{HMAC: mac, Events: 9, At: time.UnixMicro(1)},
	} {
		text, err := h.MarshalText()
		if err != nil || !is(string(text)) {
			t.Errorf("refused %q, %v", text, err)
		}
	}
	for _, value := range []string{"", ":::", "7:1::1", "07:1:ab:1", "7:1:AB:1", "7:1:abc:1", "7:1:ab:1:", "7:1:ab:1 ", "7:1:ab:1\n7:1:ab:1", "7:1:ab:1\n", "x\n7:1:ab:1", "7:a.b:ab:1"} {
		if is(value) {
			t.Errorf("took %q", value)
		}
	}
}
