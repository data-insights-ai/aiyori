// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// takenOn is a backup of a host that ran release (none: a backup of 0.5.0
// or older) as backup.sh leaves it.
func takenOn(t *testing.T, release string) string {
	t.Helper()
	backup := filepath.Join(physical(t, t.TempDir()), "2026-01-01")
	for name, content := range map[string]string{
		"database.dump.age":      sealed([]byte(testDump)),
		"attachments.tar.gz.age": sealed(secretsArchive(t, map[string]string{"file": "bytes"})),
		"secrets.tar.gz.age":     sealed(secretsArchive(t, map[string]string{"secrets_kek": "backup"})),
		"SHA256SUMS":             "",
	} {
		writeFile(t, filepath.Join(backup, name), content)
	}
	if release != "" {
		writeFile(t, filepath.Join(backup, "release"), release+"\n")
		writeFile(t, filepath.Join(backup, "audit-head"), "7:backup:ab01:1\n")
		writeFile(t, filepath.Join(backup, "schedule.env"), "BACKUP_TIME=02:30\nBACKUP_KEEP_DAYS=30\nBACKUP_COPY_TO=backup-host:aiyori/\n")
	}
	return backup
}

// restoreHost is the host of an upgrade to v1.0.0 whose age opens what
// takenOn sealed, and whose age-keygen names the identity's key. A new
// one has the release's deploy/ and an .env that names no image, no
// secrets, no record and no schedule.
func restoreHost(t *testing.T, isNew bool) upgradeHost {
	t.Helper()
	h := upgrade{running: "v0.9.3", upgradeEnv: "FROM=v0.4.9\nSTOP=\n"}.host(t)
	ageShim(t, h.bin)
	writeScript(t, filepath.Join(h.bin, "age-keygen"), "[ \"$1\" = -y ] && [ -r \"$2\" ] && echo age1operator\n")
	writeFile(t, filepath.Join(h.root, "deploy", "bundle-version"), "v1.0.0\n")
	if isNew {
		writeFile(t, filepath.Join(h.compose, ".env"), "PUBLIC_HOST=chat.example.org\n")
		if err := os.RemoveAll(filepath.Join(h.compose, ".state")); err != nil {
			t.Fatal(err)
		}
	} else {
		writeFile(t, filepath.Join(h.compose, ".state", "secrets", "secrets_kek"), "host")
	}
	return h
}

// One command puts a backup onto a new host and a broken one: its
// secrets, database and attachments, the release it was taken from, the
// audit chain against the head that came with it, and the schedule with
// the backup's settings, so the host backs up again.
func TestDeployRestoresABackup(t *testing.T) {
	t.Parallel()
	for name, isNew := range map[string]bool{"onto a new host": true, "onto the host": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := restoreHost(t, isNew)
			attachments := filepath.Join(t.TempDir(), "attachments")
			backup := takenOn(t, "v1.0.0")
			out, err := h.deploy(t, []string{"ATTACHMENTS=" + attachments}, "restore", backup, "v1.0.0")
			if err != nil {
				t.Fatalf("restore: %v\n%s", err, out)
			}
			state := filepath.Join(h.compose, ".state")
			assertFile(t, filepath.Join(state, "secrets", "secrets_kek"), "backup")
			assertFile(t, filepath.Join(state, "release"), "v1.0.0\n")
			assertFile(t, filepath.Join(state, "backup-recipients.txt"), "age1operator\n")
			if got := archived(t, []byte(readFile(t, attachments))); got["secrets/file"] != "bytes" {
				t.Errorf("unpacked %v into the volume", got)
			}
			calls := composeCalls(t, h.root)
			inOrder(t, calls, "DROP DATABASE", "pg_restore -U postgres", "up -d --wait\n", "audit-verify -anchor 7:backup:ab01:1")
			if !isNew {
				inOrder(t, calls, "stop api work", "down\n", "DROP DATABASE")
			}
			env := readFile(t, filepath.Join(h.compose, ".env"))
			for _, line := range []string{"BACKUP_TIME=02:30", "BACKUP_KEEP_DAYS=30", "BACKUP_COPY_TO=backup-host:aiyori/", strings.TrimSpace(imagesEnv("new"))} {
				if !strings.Contains(env, "\n"+line+"\n") {
					t.Errorf(".env lacks %s:\n%s", line, env)
				}
			}
			scheduled(t, h.bin, h.compose)
		})
	}
}

// inOrder checks that text holds the parts one after the other.
func inOrder(t *testing.T, text string, parts ...string) {
	t.Helper()
	rest := text
	for _, part := range parts {
		_, after, found := strings.Cut(rest, part)
		if !found {
			t.Fatalf("no %q (in order of %q):\n%s", part, parts, text)
		}
		rest = after
	}
}

// Without a release named, a new host runs the one the backup was taken
// from; a backup of an older release says nothing of it, so it is asked
// for. A restored release older than the backup's cannot read it.
func TestDeployRestoreChoosesTheRelease(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		taken, named string
		want         string
	}{
		"the backup's":        {"v1.0.0", "", ""},
		"a later one":         {"v0.9.3", "v1.0.0", ""},
		"an older one":        {"v0.9.3", "", "name the release to run"},
		"none known":          {"", "", "name the release to run"},
		"older than a backup": {"v1.2.0", "v1.0.0", "older than v1.2.0"},
		"a crafted one":       {"$(touch x)", "v1.0.0", "names no release"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := restoreHost(t, true)
			args := []string{"restore", takenOn(t, c.taken)}
			if c.named != "" {
				args = append(args, c.named)
			}
			out, err := h.deploy(t, nil, args...)
			if (err == nil) != (c.want == "") || !strings.Contains(out, c.want) {
				t.Fatalf("restore: %v, want %q\n%s", err, c.want, out)
			}
			if c.want == "" {
				assertFile(t, filepath.Join(h.compose, ".state", "release"), "v1.0.0\n")
			} else if calls := composeCalls(t, h.root); calls != "" {
				t.Errorf("changed the host:\n%s", calls)
			}
		})
	}
}

// A backup that is damaged or does not decrypt is refused while the host
// still runs.
func TestDeployRestoreChecksTheBackupFirst(t *testing.T) {
	t.Parallel()
	for name, damage := range map[string]func(backup string) []string{
		"checksums":   func(string) []string { return []string{"SUMS_FAIL=1"} },
		"attachments": func(b string) []string { writeFile(t, filepath.Join(b, "attachments.tar.gz.age"), "x"); return nil },
		"database":    func(b string) []string { writeFile(t, filepath.Join(b, "database.dump.age"), "x"); return nil },
		"secrets":     func(b string) []string { writeFile(t, filepath.Join(b, "secrets.tar.gz.age"), "x"); return nil },
		"identity":    func(string) []string { return []string{"BACKUP_IDENTITY="} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := restoreHost(t, false)
			backup := takenOn(t, "v1.0.0")
			out, err := h.deploy(t, damage(backup), "restore", backup, "v1.0.0")
			if err == nil {
				t.Fatalf("restored it:\n%s", out)
			}
			if calls := composeCalls(t, h.root); strings.Contains(calls, "stop") || strings.Contains(calls, "DROP") {
				t.Errorf("changed the host:\n%s", calls)
			}
			assertFile(t, filepath.Join(h.compose, ".state", "secrets", "secrets_kek"), "host")
			assertFile(t, filepath.Join(h.root, "deploy", "OLD"), "OLD")
		})
	}
}

// Who can write a backup store could write its schedule.env: only the
// schedule's own settings are taken, as plain words, and none the host
// sets itself.
func TestDeployRestoreTakesOnlyTheSchedulesSettings(t *testing.T) {
	t.Parallel()
	h := restoreHost(t, true)
	backup := takenOn(t, "v1.0.0")
	writeFile(t, filepath.Join(h.compose, ".env"), "PUBLIC_HOST=chat.example.org\nBACKUP_KEEP_DAYS=5\n")
	writeFile(t, filepath.Join(backup, "schedule.env"),
		"BACKUP_COPY_TO=--rsh=x\nBACKUP_TIME=$(touch x)\nBACKUP_KEEP_DAYS=30\nBACKUP_UNENCRYPTED=yes\nBACKUP_RECIPIENTS=/tmp/x\nBACKUP_ROOT=/tmp/x\n")
	out, err := h.deploy(t, nil, "restore", backup)
	if err != nil {
		t.Fatalf("restore: %v\n%s", err, out)
	}
	want := "PUBLIC_HOST=chat.example.org\nBACKUP_KEEP_DAYS=5\n" + imagesEnv("new")
	assertFile(t, filepath.Join(h.compose, ".env"), want)
}

// A restore stopped halfway runs again from its start; a chain that does
// not verify fails the command, with the host running and scheduled.
func TestDeployRestoreRunsAgainAndNamesABrokenChain(t *testing.T) {
	t.Parallel()
	h := restoreHost(t, true)
	backup := takenOn(t, "v1.0.0")
	out, err := h.deploy(t, []string{signalAt(t, "KILL", "NEW up -d --wait")}, "restore", backup)
	if err == nil {
		t.Fatalf("the killed restore passed:\n%s", out)
	}
	out, err = h.deploy(t, []string{"AUDIT_REFUSES=all"}, "restore", backup)
	if err == nil || !strings.Contains(out, "its audit chain does not verify") {
		t.Fatalf("restore again: %v\n%s", err, out)
	}
	assertFile(t, filepath.Join(h.compose, ".state", "release"), "v1.0.0\n")
	scheduled(t, h.bin, h.compose)
}

// A backup of 0.5.1 or later comes with the head of its audit chain. One
// without it, or with an empty chain's, was changed, unless the operator
// says otherwise; an older one has none, so its chain is verified from its
// start, and both say so.
func TestDeployRestoreHoldsABackupToItsHead(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		release, head string
		word          string
		wantOK        bool
	}{
		"0.5.1 without a head":          {"v0.5.1", "", "", false},
		"0.5.1 with an empty chain's":   {"v0.5.1", "0:::", "", false},
		"0.5.1 and the operator's word": {"v0.5.1", "", "yes", true},
		"0.5.0":                         {"v0.5.0", "", "", true},
		"of an unnamed release":         {"", "", "", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := restoreHost(t, true)
			backup := takenOn(t, c.release)
			head := filepath.Join(backup, "audit-head")
			if err := os.RemoveAll(head); err != nil {
				t.Fatal(err)
			}
			if c.head != "" {
				writeFile(t, head, c.head+"\n")
			}
			out, err := h.deploy(t, []string{"DATABASE_RESTORED=" + c.word}, "restore", backup, "v1.0.0")
			if (err == nil) != c.wantOK {
				t.Fatalf("restore: %v, want success %v\n%s", err, c.wantOK, out)
			}
			_, err = os.Stat(filepath.Join(h.compose, ".state", "metrics", "audit-anchor.prom"))
			if (err == nil) != c.wantOK || strings.Contains(out, "VERIFIED WITHOUT AN ANCHOR") != c.wantOK {
				t.Errorf("recorded the waiver %v, want %v\n%s", err == nil, c.wantOK, out)
			}
			if !c.wantOK && strings.Contains(composeCalls(t, h.root), "DROP DATABASE") {
				t.Error("dropped the database first")
			}
		})
	}
}
