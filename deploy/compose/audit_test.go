// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bds421/rho-kit/observability/v2/auditlog"
)

// A rollback that restores the backup's database puts back the head that
// was kept for it, and keeps the newer one aside: against that one the
// restored chain, and so every later upgrade, would fail.
func TestDeployRollbackPutsTheAuditHeadBack(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
			t.Parallel()
			h := upgrade{running: "v0.4.9", upgradeEnv: running}.host(t)
			state := filepath.Join(h.compose, ".state")
			writeFile(t, filepath.Join(state, "audit-head"), kept+"\n")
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

// backupOf050 leaves in backups what the release and the rollback of 0.5.0
// leave of an upgrade from v0.4.9: the backup taken two hours ago, and
// what the rollback wrote an hour ago, when it recorded v0.4.9 again. The
// host's audit head was kept head ago.
func backupOf050(t *testing.T, state, backups string, head time.Duration) string {
	t.Helper()
	backup := filepath.Join(backups, "2026-01-01-before-v0.5.0")
	taken, back := time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour)
	for name, content := range map[string]string{"stopped": "", "release.previous": "v0.4.9\n", "SHA256SUMS": "", "images.checked": imagesEnv("old")} {
		writeFile(t, filepath.Join(backup, name), content)
	}
	for path, at := range map[string]time.Time{
		filepath.Join(backup, "SHA256SUMS"):     taken,
		filepath.Join(backup, "images.checked"): back,
		filepath.Join(state, "release"):         back,
		filepath.Join(state, "audit-head"):      time.Now().Add(-head),
	} {
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	return backup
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

// stops049 is the upgrade.env of a release that stops 0.4.9.
const stops049 = "FROM=v0.4.9\nSTOP=v0.5.0\n"

// A host an operator took back to 0.4.9 with the deploy.sh of 0.5.0 keeps
// the head of the database that is gone. The next upgrade explains it by
// the backup that rollback restored and needs nobody, once: the new head
// is held to as any.
func TestDeployUpgradesAHostRolledBackBy050(t *testing.T) {
	t.Parallel()
	backups := physical(t, t.TempDir())
	h := upgrade{running: "v0.4.9", upgradeEnv: stops049, backups: backups}.host(t)
	writeScript(t, filepath.Join(h.bin, "flock"), "exit 0\n")
	state := filepath.Join(h.compose, ".state")
	backupOf050(t, state, backups, 90*time.Minute)
	out, err := h.deploy(t, []string{"AUDIT_REFUSES=7:before:ab01:1", "BACKUP_OF_050=1"}, "release", "v1.0.0")
	if err != nil {
		t.Fatalf("release: %v\n%s", err, out)
	}
	waived(t, state, out, true)
	assertFile(t, filepath.Join(state, "audit-head"), "7:NEW:ab01:1\n")
	out, err = h.deploy(t, []string{"AIYORI_LOCKED=1", "AUDIT_REFUSES=7:NEW:ab01:1"}, "audit")
	if err == nil {
		t.Errorf("waived the anchor twice:\n%s", out)
	}
}

// Whatever else happened on the host explains no chain that lacks its
// head, however often the upgrade is tried: each fails, goes back and
// names the operator's word, which alone lets the last one pass.
func TestDeployNeverWaivesTheAnchorOfATruncatedChain(t *testing.T) {
	t.Parallel()
	const hour = time.Hour
	for name, before := range map[string]func(t *testing.T, state, backups string){
		"never rolled back": func(*testing.T, string, string) {},
		// The head was kept before the upgrade that failed took its backup.
		"rolled back by the release itself": func(t *testing.T, state, backups string) { backupOf050(t, state, backups, 3*hour) },
		"audited since the rollback":        func(t *testing.T, state, backups string) { backupOf050(t, state, backups, hour/2) },
		"the rollback restored nothing": func(t *testing.T, state, backups string) {
			if err := os.Remove(filepath.Join(backupOf050(t, state, backups, hour*3/2), "images.checked")); err != nil {
				t.Fatal(err)
			}
		},
		"the last rollback was refused": func(t *testing.T, state, backups string) {
			now := time.Now()
			if err := os.Chtimes(filepath.Join(backupOf050(t, state, backups, hour*3/2), "images.checked"), now, now); err != nil {
				t.Fatal(err)
			}
		},
		"of an upgrade without a stop": func(t *testing.T, state, backups string) {
			if err := os.Remove(filepath.Join(backupOf050(t, state, backups, hour*3/2), "stopped")); err != nil {
				t.Fatal(err)
			}
		},
		"the chain failed against this head": func(t *testing.T, state, backups string) {
			backupOf050(t, state, backups, hour*3/2)
			writeFile(t, filepath.Join(state, "audit-head.refused"), "7:before:ab01:1\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			backups := physical(t, t.TempDir())
			h := upgrade{running: "v0.4.9", upgradeEnv: stops049, backups: backups}.host(t)
			writeScript(t, filepath.Join(h.bin, "flock"), "exit 0\n")
			state := filepath.Join(h.compose, ".state")
			old := time.Now().Add(-24 * hour)
			for _, file := range []string{"release", "audit-head"} {
				if err := os.Chtimes(filepath.Join(state, file), old, old); err != nil {
					t.Fatal(err)
				}
			}
			before(t, state, backups)
			needsTheWord(t, h, state)
		})
	}
}

// This script's own rollback settles the head with the database, so what it
// leaves on the host explains no chain that lacks that head afterwards:
// whatever the backup held, whichever of the two was younger, and whether
// or not the chain verified right after it.
func TestDeployRollbackIsNoReasonToWaiveTheAnchor(t *testing.T) {
	t.Parallel()
	for _, carries := range []string{"", "7:backup:ab01:1\n"} {
		for name, kept := range map[string]time.Duration{"head older": 3 * time.Hour, "head newer": 90 * time.Minute} {
			for _, refuses := range []string{"none", "all"} {
				t.Run(name+" carries "+strings.TrimSpace(carries)+" refuses "+refuses, func(t *testing.T) {
					t.Parallel()
					ownRollback(t, carries, kept, refuses)
				})
			}
		}
	}
}

// ownRollback rolls a host back to v0.4.9 with this script and a backup
// that carries that head, on a host whose head was kept so long ago, and
// releases twice onto a chain that lacks the head it left.
func ownRollback(t *testing.T, carries string, kept time.Duration, refuses string) {
	t.Helper()
	backups := physical(t, t.TempDir())
	h := upgrade{running: "v0.4.9", upgradeEnv: stops049, backups: backups}.host(t)
	writeScript(t, filepath.Join(h.bin, "flock"), "exit 0\n")
	state := filepath.Join(h.compose, ".state")
	writeFile(t, filepath.Join(state, "secrets", "secrets_kek"), "x")
	backup := backupOf050(t, state, backups, kept)
	if err := os.Remove(filepath.Join(backup, "images.checked")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(backup, "images.env.previous"), imagesEnv("old"))
	writeFile(t, filepath.Join(backup, "database.dump"), testDump)
	if carries != "" {
		writeFile(t, filepath.Join(backup, "audit-head"), carries)
	}
	run(t, h.root, "tar", "-czf", filepath.Join(backup, "deploy.previous.tar.gz"), "--exclude", ".state", "--exclude", ".env", "deploy")
	out, err := h.deploy(t, []string{"AUDIT_REFUSES=" + refuses}, "rollback", backup)
	if err != nil {
		t.Fatalf("rollback: %v\n%s", err, out)
	}
	path := filepath.Join(state, "audit-head")
	if _, err := os.Stat(path); os.IsNotExist(err) && carries == "" && refuses == "all" {
		return // it lost its head, which every later check says
	}
	head := readFile(t, path)
	spread(t, path, filepath.Join(backup, "images.checked"), filepath.Join(state, "release"))
	for range 2 {
		// The bar of the first failure must not be what stops the second.
		if err := os.RemoveAll(path + ".refused"); err != nil {
			t.Fatal(err)
		}
		out, err := h.deploy(t, []string{"AUDIT_REFUSES=" + strings.TrimSpace(head), "BACKUP_OF_050=1"}, "release", "v1.0.0")
		if err == nil || strings.Contains(out, "WITHOUT AN ANCHOR") || !strings.Contains(out, "DATABASE_RESTORED=yes") {
			t.Fatalf("release: %v, want the operator's word asked for\n%s", err, out)
		}
		assertFile(t, path, head)
	}
}

// spread puts the files' times a minute apart in the order they were
// written, as macOS' bash compares whole seconds. A file that is as old as
// it was stays before all others.
func spread(t *testing.T, paths ...string) {
	t.Helper()
	written := map[string]time.Time{}
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		written[path] = info.ModTime()
	}
	slices.SortStableFunc(paths, func(a, b string) int { return written[a].Compare(written[b]) })
	for i, path := range paths {
		at := time.Now().Add(time.Duration(i-len(paths)) * time.Minute)
		if time.Since(written[path]) > time.Hour {
			at = written[path]
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

// A rollback that refuses the backup restored nothing, and leaves nothing
// in the backup that says it did.
func TestDeployRefusedRollbackLeavesNoEvidence(t *testing.T) {
	t.Parallel()
	h := upgrade{running: "v0.9.3", upgradeEnv: stopping}.host(t)
	out, err := h.deploy(t, nil, "release", "v1.0.0")
	if err != nil {
		t.Fatalf("release: %v\n%s", err, out)
	}
	out, err = h.deploy(t, []string{"SUMS_FAIL=1"}, "rollback", h.backup)
	if err == nil || !strings.Contains(out, "does not match its SHA256SUMS") {
		t.Fatalf("rollback: %v\n%s", err, out)
	}
	absent(t, filepath.Join(h.backup, "images.checked"))
}

// Only a chain that was read and does not hold the kept head bars the
// waiver: a check that could not run says nothing about the chain, and a
// head the rollback explains is no failure of it.
func TestDeployAuditBarsTheWaiverOnlyForAChainItRead(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		refuses            string
		rolledBack, barred bool
	}{
		"read, lacks the head":               {"7:before:ab01:1", false, true},
		"could not run":                      {"all", false, false},
		"rolled back, then could not run":    {"all", true, false},
		"rolled back, the head is explained": {"7:before:ab01:1", true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			backups := physical(t, t.TempDir())
			h := upgrade{running: "v0.4.9", upgradeEnv: running, backups: backups}.host(t)
			state := filepath.Join(h.compose, ".state")
			if c.rolledBack {
				backupOf050(t, state, backups, 90*time.Minute)
			}
			out, err := h.deploy(t, []string{"AUDIT_REFUSES=" + c.refuses}, "audit")
			if passes := c.rolledBack && c.refuses != "all"; (err == nil) != passes {
				t.Fatalf("audit: %v, want success %v\n%s", err, passes, out)
			}
			_, err = os.Stat(filepath.Join(state, "audit-head.refused"))
			if (err == nil) != c.barred {
				t.Errorf("barred the waiver %v, want %v\n%s", err == nil, c.barred, out)
			}
		})
	}
}

// needsTheWord releases twice onto a host whose chain lacks its head, the
// second time with a BACKUP_DIR elsewhere, and then with the operator's
// word, which alone passes.
func needsTheWord(t *testing.T, h upgradeHost, state string) {
	t.Helper()
	for _, elsewhere := range []string{"", filepath.Join(h.root, "elsewhere")} {
		out, err := h.deploy(t, []string{"AUDIT_REFUSES=7:before:ab01:1", "BACKUP_OF_050=1", "BACKUP_DIR=" + elsewhere}, "release", "v1.0.0")
		if err == nil || !strings.Contains(out, "DATABASE_RESTORED=yes") {
			t.Fatalf("release: %v, want the operator's word asked for\n%s", err, out)
		}
		waived(t, state, out, false)
		assertFile(t, filepath.Join(state, "release"), "v0.4.9\n")
		assertFile(t, filepath.Join(state, "audit-head"), "7:before:ab01:1\n")
	}
	out, err := h.deploy(t, []string{"AUDIT_REFUSES=7:before:ab01:1", "DATABASE_RESTORED=yes"}, "release", "v1.0.0")
	if err != nil {
		t.Fatalf("release with the operator's word: %v\n%s", err, out)
	}
	waived(t, state, out, true)
}

// A host that ran a release and keeps no head has lost it: the schedule's
// check says so instead of starting over, which only a person may.
func TestDeployScheduledAuditNeedsAHead(t *testing.T) {
	t.Parallel()
	h := upgrade{running: "v0.9.3", upgradeEnv: running}.host(t)
	state := filepath.Join(h.compose, ".state")
	if err := os.Remove(filepath.Join(state, "audit-head")); err != nil {
		t.Fatal(err)
	}
	out, err := h.deploy(t, []string{"AIYORI_LOCKED=1", "AIYORI_SCHEDULED=1"}, "audit")
	if err == nil || !strings.Contains(out, "keeps no audit head") {
		t.Errorf("scheduled audit: %v\n%s", err, out)
	}
	absent(t, filepath.Join(state, "audit-head"))
	absent(t, filepath.Join(state, "metrics", "audit-anchor.prom"))
	if got := readFile(t, filepath.Join(state, "metrics", "audit.prom")); !strings.Contains(got, "\naiyori_audit_verify_failed 1\n") {
		t.Errorf("audit.prom:\n%s", got)
	}
	out, err = h.deploy(t, nil, "audit")
	if err != nil || !strings.Contains(out, "VERIFIED WITHOUT AN ANCHOR") {
		t.Errorf("audit by hand: %v\n%s", err, out)
	}
}

// The kept head stays until the chain passed every check, also where the
// operator's word lets it be verified from its start.
func TestDeployAuditKeepsTheHeadUntilTheChainPassed(t *testing.T) {
	t.Parallel()
	for _, entries := range []string{"t", ""} {
		h := upgrade{running: "v0.9.3", upgradeEnv: running}.host(t)
		state := filepath.Join(h.compose, ".state")
		out, err := h.deploy(t, []string{"DATABASE_RESTORED=yes", "AUDIT_REFUSES=7:before:ab01:1", "AUDIT_PRINTS=0:::", "AUDIT_ENTRIES=" + entries}, "audit")
		if err == nil {
			t.Errorf("entries %q: took an empty chain:\n%s", entries, out)
		}
		waived(t, state, out, false)
		assertFile(t, filepath.Join(state, "audit-head"), "7:before:ab01:1\n")
	}
}

// audit-verify that saw no entry of a database that has some checked
// nothing.
func TestDeployAuditRefusesAnEmptyChainOfAFullDatabase(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	const hostile = "7:NEW:ab01:1\" -retention=1"
	for name, c := range map[string]struct{ prints, kept, want string }{
		"printed":           {hostile, "7:kept:ab01:1\n", "audit-verify printed no head"},
		"printed on a line": {"7:NEW:ab01:1\nversion: v9.9.9", "7:kept:ab01:1\n", "audit-verify printed no head"},
		"kept":              {"", hostile + "\n", "holds no audit head"},
		"kept in two lines": {"", "7:kept:ab01:1\n7:kept:ab01:1\n", "holds no audit head"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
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
	t.Parallel()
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
	for _, value := range []string{
		"", ":::", "7:1::1", "07:1:ab:1", "7:1:AB:1", "7:1:abc:1", "7:1:ab:1:", "7:1:ab:1 ",
		"7:1:ab:1\n7:1:ab:1", "7:1:ab:1\n", "x\n7:1:ab:1", "7:a.b:ab:1",
	} {
		if is(value) {
			t.Errorf("took %q", value)
		}
	}
}
