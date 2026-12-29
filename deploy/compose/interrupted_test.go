// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// signalAt makes the host's next compose call of that release and those
// arguments signal deploy.sh and all it runs.
func signalAt(t *testing.T, signal, call string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "signal-at")
	writeFile(t, path, signal+" "+call+"\n")
	return "SIGNAL_AT=" + path
}

// A release that a signal stops once the host has changed (the SSH
// session drops, Ctrl-C, a shutdown) goes back to the release before, as
// one that fails does, with the backup's database after a stop.
func TestDeployRollsBackWhenAReleaseIsStopped(t *testing.T) {
	t.Parallel()
	for _, signal := range []string{"HUP", "INT", "TERM"} {
		for name, upgradeEnv := range map[string]string{"with a stop": stopping, "without": running} {
			t.Run(signal+" "+name, func(t *testing.T) {
				t.Parallel()
				h := upgrade{running: "v0.9.3", upgradeEnv: upgradeEnv}.host(t)
				out, err := h.deploy(t, []string{signalAt(t, signal, "NEW up -d --wait")}, "release", "v1.0.0")
				if err == nil {
					t.Fatalf("the stopped release passed:\n%s", out)
				}
				h.asBefore(t)
				if restored := strings.Contains(composeCalls(t, h.root), "DROP DATABASE"); restored != (upgradeEnv == stopping) {
					t.Errorf("restored the database %v:\n%s", restored, out)
				}
				if signal == "HUP" {
					// Nobody reads the terminal any more.
					out = readFile(t, filepath.Join(h.compose, ".state", "release.log"))
				}
				if !strings.Contains(out, "rolled back; the release before runs again") {
					t.Errorf("did not say so:\n%s", out)
				}
			})
		}
	}
}

// A release stopped between the stop of the roles and its backup starts
// them again.
func TestDeployStartsTheRolesAgainWhenAReleaseIsStopped(t *testing.T) {
	t.Parallel()
	for _, signal := range []string{"HUP", "INT", "TERM"} {
		t.Run(signal, func(t *testing.T) {
			t.Parallel()
			h := upgrade{running: "v0.9.3", upgradeEnv: stopping}.host(t)
			out, err := h.deploy(t, []string{signalAt(t, signal, "OLD stop api work")}, "release", "v1.0.0")
			if err == nil || composeCalls(t, h.root) != "stop api work\nstart api work\n" {
				t.Errorf("release: %v\n%s\n%s", err, composeCalls(t, h.root), out)
			}
		})
	}
}

// A release whose output nobody reads any more, as over a connection that
// broke, still rolls back.
func TestDeployRollsBackWithoutAReader(t *testing.T) {
	t.Parallel()
	h := upgrade{running: "v0.9.3", upgradeEnv: stopping}.host(t)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), filepath.Join(h.compose, "deploy.sh"), "release", "v1.0.0")
	cmd.Env, cmd.Stdout, cmd.Stderr = h.env, w, w
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	seen := ""
	for !strings.Contains(seen, "backup complete") && !strings.Contains(seen, "stops the api") {
		b := make([]byte, 4096)
		n, err := r.Read(b)
		seen += string(b[:n])
		if err != nil && err != io.EOF {
			t.Fatal(err)
		}
		if err == io.EOF {
			t.Fatalf("ended early:\n%s", seen)
		}
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("a release without a reader passed")
	}
	log := readFile(t, filepath.Join(h.compose, ".state", "release.log"))
	if calls := composeCalls(t, h.root); !strings.Contains(calls, "start api work") && !strings.Contains(log, "rolled back; the release before runs again") {
		t.Errorf("left the host stopped:\n%s\n%s", calls, log)
	}
}

// A release that nothing could end (the host lost power) is finished by
// the next one: with the first one's backup as the way back, since a new
// one would hold the half-made upgrade.
func TestDeployGoesOnFromAnUnfinishedRelease(t *testing.T) {
	t.Parallel()
	for name, upgradeEnv := range map[string]string{"with a stop": stopping, "without": running} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := upgrade{running: "v0.9.3", upgradeEnv: upgradeEnv}.host(t)
			out, err := h.deploy(t, []string{signalAt(t, "KILL", "NEW up -d --wait")}, "release", "v1.0.0")
			if err == nil {
				t.Fatalf("the killed release passed:\n%s", out)
			}
			dump := filepath.Join(h.backup, "database.dump")
			old := time.Now().Add(-time.Hour)
			if err := os.Chtimes(dump, old, old); err != nil {
				t.Fatal(err)
			}

			out, err = h.deploy(t, nil, "release", "v1.0.0")
			if err != nil || !strings.Contains(out, "with "+h.backup+" as its way back") {
				t.Fatalf("release again: %v\n%s", err, out)
			}
			assertFile(t, filepath.Join(h.compose, ".state", "release"), "v1.0.0\n")
			assertFile(t, filepath.Join(h.compose, ".env"), "PUBLIC_HOST=chat.example.org\n"+imagesEnv("new"))
			if info, err := os.Stat(dump); err != nil || !info.ModTime().Equal(old) {
				t.Errorf("took another backup: %v", err)
			}
			out, err = h.deploy(t, nil, "rollback", h.backup)
			if err != nil {
				t.Fatalf("rollback: %v\n%s", err, out)
			}
			h.asBefore(t)
		})
	}
}

// The deploy.sh of 0.5.0 and older unpacks the new deploy/ before it
// writes the images: stopped in between, the host has the new scripts and
// the old images, and the next release still knows it is unfinished.
func TestDeployGoesOnFromAReleaseStoppedBeforeItsImages(t *testing.T) {
	t.Parallel()
	h := upgrade{running: "v0.9.3", upgradeEnv: stopping}.host(t)
	script := filepath.Join(h.compose, "deploy.sh")
	const first = "\tuse_images \"$1/images.checked\"\n\tunpack \"$1/deploy-$2.tar.gz\"\n"
	old := readFile(t, script)
	killed := strings.Replace(old, first, "\tunpack \"$1/deploy-$2.tar.gz\"\n\tkill -s KILL 0\n", 1)
	if killed == old {
		t.Fatal("put does not write the images, then deploy/")
	}
	writeScript(t, script, killed)
	out, err := h.deploy(t, nil, "release", "v1.0.0")
	if err == nil {
		t.Fatalf("the killed release passed:\n%s", out)
	}
	assertFile(t, filepath.Join(h.compose, "..", "NEW"), "NEW")
	assertFile(t, filepath.Join(h.compose, ".env"), "PUBLIC_HOST=chat.example.org\n"+imagesEnv("old"))
	out, err = h.deploy(t, nil, "release", "v1.0.0")
	if err != nil || !strings.Contains(out, "with "+h.backup+" as its way back") {
		t.Fatalf("release again: %v\n%s", err, out)
	}
	out, err = h.deploy(t, nil, "rollback", h.backup)
	if err != nil {
		t.Fatalf("rollback: %v\n%s", err, out)
	}
	h.asBefore(t)
}

// A rollback cut off once the database is back, before deploy/ is, leaves
// the release unfinished as it was, wherever that release was cut off: the
// next one goes on with the same backup and takes none of the half-made host.
func TestDeployGoesOnAfterARollbackCutOffAtTheDatabase(t *testing.T) {
	t.Parallel()
	for name, images := range map[string]string{"new images": "new", "old images": "old"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := upgrade{running: "v0.9.3", upgradeEnv: stopping}.host(t)
			out, err := h.deploy(t, []string{signalAt(t, "KILL", "NEW up -d --wait")}, "release", "v1.0.0")
			if err == nil {
				t.Fatalf("the killed release passed:\n%s", out)
			}
			writeFile(t, filepath.Join(h.compose, ".env"), "PUBLIC_HOST=chat.example.org\n"+imagesEnv(images))
			script := filepath.Join(h.compose, "deploy.sh")
			whole := readFile(t, script)
			const unpacks = "\t[ -n \"$unpacked\" ] || unpack \"$backup/deploy.previous.tar.gz\"\n"
			if strings.Count(whole, unpacks) != 1 {
				t.Fatal("rollback does not unpack deploy.previous.tar.gz")
			}
			writeScript(t, script, strings.Replace(whole, unpacks, "\tkill -s KILL 0\n", 1))
			out, err = h.deploy(t, nil, "rollback", h.backup)
			if err == nil || !strings.Contains(composeCalls(t, h.root), "DROP DATABASE") {
				t.Fatalf("rollback: %v\n%s", err, out)
			}
			writeScript(t, script, whole)
			out, err = h.deploy(t, nil, "release", "v1.0.0")
			if err != nil || !strings.Contains(out, "with "+h.backup+" as its way back") {
				t.Fatalf("release again: %v\n%s", err, out)
			}
		})
	}
}

// A rollback or restore stopped after the backup's secrets took the
// host's place, and before the stack went down for it, takes it down when
// it runs again: the containers still mount the secrets before.
func TestDeployTakesTheStackDownForTheSecretsAfterAnInterruption(t *testing.T) {
	t.Parallel()
	const initSQL = "OLD exec -T postgres psql -U postgres -d aiyori -v ON_ERROR_STOP=1 -q -f /docker-entrypoint-initdb.d/init.sql"
	for name, c := range map[string]struct {
		at   string
		args func(backup string) []string
	}{
		"rollback": {initSQL, func(backup string) []string { return []string{"rollback", backup} }},
		"restore":  {"OLD down", func(backup string) []string { return []string{"restore", backup, "v1.0.0"} }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := restoreHost(t, false)
			backup := takenOn(t, "v0.9.3")
			writeFile(t, filepath.Join(backup, "images.env.previous"), imagesEnv("old"))
			writeFile(t, filepath.Join(backup, "stopped"), "")
			run(t, h.root, "tar", "-czf", filepath.Join(backup, "deploy.previous.tar.gz"), "--exclude", ".state", "--exclude", ".env", "deploy")
			out, err := h.deploy(t, []string{signalAt(t, "KILL", c.at)}, c.args(backup)...)
			if err == nil {
				t.Fatalf("the killed %s passed:\n%s", name, out)
			}
			assertFile(t, filepath.Join(h.compose, ".state", "secrets", "secrets_kek"), "backup")
			before := len(composeCalls(t, h.root))
			for _, down := range []bool{true, false} {
				out, err = h.deploy(t, nil, c.args(backup)...)
				if err != nil {
					t.Fatalf("%s again: %v\n%s", name, err, out)
				}
				calls := composeCalls(t, h.root)
				if strings.Contains(calls[before:], "\ndown\n") != down {
					t.Errorf("took the stack down %v, want %v:\n%s", !down, down, calls[before:])
				}
				before = len(calls)
			}
		})
	}
}

// When going on fails too, a database people may have used since the
// backup is not dropped by the script: the operator decides. Without a
// stop nothing is lost, so it goes back by itself.
func TestDeployDropsNoDatabaseWhenGoingOnFails(t *testing.T) {
	t.Parallel()
	for name, upgradeEnv := range map[string]string{"with a stop": stopping, "without": running} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := upgrade{running: "v0.9.3", upgradeEnv: upgradeEnv, smokeFails: true}.host(t)
			out, err := h.deploy(t, []string{signalAt(t, "KILL", "NEW up -d --wait")}, "release", "v1.0.0")
			if err == nil {
				t.Fatalf("the killed release passed:\n%s", out)
			}
			out, err = h.deploy(t, nil, "release", "v1.0.0")
			if err == nil {
				t.Fatalf("the failing release passed:\n%s", out)
			}
			if strings.Contains(composeCalls(t, h.root), "DROP DATABASE") {
				t.Errorf("dropped the database:\n%s", out)
			}
			if upgradeEnv == running {
				h.asBefore(t)
			} else if !strings.Contains(out, "deploy.sh rollback "+h.backup) {
				t.Errorf("did not name the way back:\n%s", out)
			}
		})
	}
}

// A release that failed can be tried again the same day: its backup has
// the time in its name, which the clean-up knows.
func TestDeployTriesAReleaseAgainTheSameDay(t *testing.T) {
	t.Parallel()
	backups := physical(t, t.TempDir())
	h := upgrade{running: "v0.9.3", upgradeEnv: running, backups: backups, smokeFails: true}.host(t)
	out, err := h.deploy(t, nil, "release", "v1.0.0")
	if err == nil {
		t.Fatalf("the failing release passed:\n%s", out)
	}
	h.asBefore(t)
	out, err = h.deploy(t, nil, "release", "v1.0.0")
	if err != nil {
		t.Fatalf("release again: %v\n%s", err, out)
	}
	left, err := filepath.Glob(filepath.Join(backups, "*"))
	if err != nil || len(left) != 1 || !strings.Contains(left[0], "-before-v1.0.0-") {
		t.Errorf("backups %v, %v; want the second alone", left, err)
	}
}

// Back on a release whose deploy.sh takes only one backup of a release a
// day, the failed one's backup makes way for the next.
func TestDeployRollbackMakesWayForAnOlderRelease(t *testing.T) {
	t.Parallel()
	backups := physical(t, t.TempDir())
	h := upgrade{running: "v0.9.3", upgradeEnv: running, backups: backups, smokeFails: true}.host(t)
	for _, script := range []string{"../upgrade.sh", "deploy.sh", "schedule.sh"} {
		path := filepath.Join(h.compose, script)
		writeFile(t, path, strings.ReplaceAll(readFile(t, path), "release_backup_pattern", "older_pattern"))
	}
	out, err := h.deploy(t, nil, "release", "v1.0.0")
	if err == nil {
		t.Fatalf("the failing release passed:\n%s", out)
	}
	h.asBefore(t)
	day := filepath.Join(backups, time.Now().Format(time.DateOnly)+"-before-v1.0.0")
	absent(t, day)
	if left, err := filepath.Glob(day + "-*"); err != nil || len(left) != 1 {
		t.Errorf("backups %v, %v; want the failed release's by its time", left, err)
	}
}
