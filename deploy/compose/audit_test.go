// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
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

// The kept head names entries the database lacks. The database cannot
// explain that itself: whoever may drop entries may recreate it too. So a
// plain audit and the schedule's fail, keep the head, and take a failed
// run's output for none; only the operator's word lets the chain be
// verified from its start, loudly and for the alert.
func TestDeployAuditHoldsTheChainToItsHead(t *testing.T) {
	const kept, word = "7:kept:ab01:1", "DATABASE_RESTORED=yes"
	for name, c := range map[string]struct {
		refuses        string
		settings       []string
		wantOK, waived bool
	}{
		"verifies":                        {"", nil, true, false},
		"verifies, and the word":          {"", []string{word}, true, false},
		"truncated or recreated":          {kept, nil, false, false},
		"so in the schedule's audit":      {kept, []string{"AIYORI_LOCKED=1", "AIYORI_SCHEDULED=1"}, false, false},
		"so inside a lock, no release":    {kept, []string{"AIYORI_LOCKED=1"}, false, false},
		"the operator restored it":        {kept, []string{word}, true, true},
		"the word for a chain that broke": {"all", []string{word}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := upgrade{running: "v0.4.9", upgradeEnv: running}.host(t)
			state := filepath.Join(h.compose, ".state")
			writeFile(t, filepath.Join(state, "audit-head"), kept+"\n")
			rolledBack(t, state)
			out, err := h.deploy(t, append(c.settings, "AUDIT_REFUSES="+c.refuses), "audit")
			if (err == nil) != c.wantOK || !c.wantOK && !strings.Contains(out, word) {
				t.Fatalf("audit: %v, want success %v\n%s", err, c.wantOK, out)
			}
			want := map[bool]string{true: "7:OLD:ab01:1\n", false: kept + "\n"}[c.wantOK]
			assertFile(t, filepath.Join(state, "audit-head"), want)
			waived(t, state, out, c.waived)
			got := readFile(t, filepath.Join(state, "metrics", "audit.prom"))
			if failed := strings.Contains(got, "\naiyori_audit_verify_failed 1\n"); failed == c.wantOK ||
				strings.Contains(got, "\naiyori_audit_verify_last_success_timestamp_seconds ") != c.wantOK {
				t.Errorf("audit.prom:\n%s", got)
			}
		})
	}
}

// rolledBack leaves the state as the rollback of 0.5.0 or older does: the
// release put back recorded an hour after the audit head was kept.
func rolledBack(t *testing.T, state string) {
	t.Helper()
	kept := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(state, "audit-head"), kept, kept); err != nil {
		t.Fatal(err)
	}
}

// waived checks whether the chain was verified without its kept head, and
// that this is said, recorded for AuditAnchorWaived and the head set aside.
func waived(t *testing.T, state, out string, want bool) {
	t.Helper()
	_, err := os.Stat(filepath.Join(state, "metrics", "audit-anchor.prom"))
	aside, globErr := filepath.Glob(filepath.Join(state, "audit-head.replaced-*"))
	said := strings.Contains(out, "WARNING: THE AUDIT CHAIN IS VERIFIED WITHOUT AN ANCHOR")
	if globErr != nil || (err == nil) != want || said != want || (len(aside) == 1) != want {
		t.Errorf("waived the anchor: recorded %v, said %v, heads aside %v; want %v\n%s", err == nil, said, aside, want, out)
	}
}

// A host the deploy.sh of 0.5.0 took back to 0.4.9 keeps the newer
// release's head. The next upgrade explains it by what that rollback left on
// the host and needs nobody, once: the new head is held to as any. A host
// without that trace, or on a release whose rollback puts the head back,
// fails the upgrade, which goes back.
func TestDeployUpgradesAHostRolledBackBy050(t *testing.T) {
	const stops = "FROM=v0.4.9\nSTOP=v0.5.0\n"
	for name, c := range map[string]struct {
		running            string
		rolledBack, wantOK bool
	}{
		"rolled back to 0.4.9":       {"v0.4.9", true, true},
		"never rolled back":          {"v0.4.9", false, false},
		"rolled back by this script": {"v0.5.1", true, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := upgrade{running: c.running, upgradeEnv: stops}.host(t)
			writeScript(t, filepath.Join(h.bin, "flock"), "exit 0\n")
			state := filepath.Join(h.compose, ".state")
			if c.rolledBack {
				rolledBack(t, state)
			}
			refuses := "AUDIT_REFUSES=7:before:ab01:1"
			out, err := h.deploy(t, []string{refuses, "BACKUP_OF_050=1"}, "release", "v1.0.0")
			if (err == nil) != c.wantOK {
				t.Fatalf("release: %v, want success %v\n%s", err, c.wantOK, out)
			}
			if !c.wantOK {
				assertFile(t, filepath.Join(state, "release"), c.running+"\n")
				return
			}
			waived(t, state, out, true)
			assertFile(t, filepath.Join(state, "audit-head"), "7:NEW:ab01:1\n")
			out, err = h.deploy(t, []string{"AIYORI_LOCKED=1", "AUDIT_REFUSES=7:NEW:ab01:1"}, "audit")
			if err == nil {
				t.Errorf("waived the anchor twice:\n%s", out)
			}
		})
	}
}

// audit-verify that saw no entry of a database that has some checked
// nothing.
func TestDeployAuditRefusesAnEmptyChainOfAFullDatabase(t *testing.T) {
	for entries, wantOK := range map[string]bool{"t": false, "f": true, "": false} {
		h := upgrade{running: "v0.9.3", upgradeEnv: running}.host(t)
		out, err := h.deploy(t, []string{"AUDIT_PRINTS=0:::", "AUDIT_ENTRIES=" + entries}, "audit")
		if (err == nil) != wantOK || strings.Contains(out, "saw no entry") == wantOK {
			t.Errorf("entries %q: %v, want success %v\n%s", entries, err, wantOK, out)
		}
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
