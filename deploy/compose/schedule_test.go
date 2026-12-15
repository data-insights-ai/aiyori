// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The lines the operations manual up to 0.4.3 had the operator add by
// hand, as an operator copied them: the daily backup with its comment,
// a monthly audit, and the WAL archive's two lines with theirs.
const (
	handBackup = "# crontab of the operator who runs Compose, in the directory that holds deploy/\n" +
		"15 3 * * * deploy/compose/backup.sh /var/backups/aiyori/$(date +\\%F) && " +
		"rsync -a --delete /var/backups/aiyori/ backup-host:aiyori/ && " +
		"find /var/backups/aiyori -mindepth 1 -maxdepth 1 -mtime +14 -exec rm -rf {} +\n"
	handAudit = "0 4 1 * * cd /opt/aiyori && deploy/compose/deploy.sh audit\n"
	handWAL   = "# every 5 minutes: encrypt the archived segments older than a minute (cp may still write a newer one), then move them off the host\n" +
		"*/5 * * * * cd /var/lib/docker/volumes/aiyori_postgres/_data/wal-archive && " +
		"find . -type f -mmin +1 ! -name '*.age' " +
		"-exec sh -c 'age -R /opt/aiyori/deploy/compose/.state/backup-recipients.txt -o \"$1.age\" \"$1\" && rm \"$1\"' _ {} \\; && " +
		"rsync -a --remove-source-files --include '*.age' --exclude '*' ./ backup-host:aiyori-wal/\n" +
		"# weekly: a base backup the segments replay onto (keep the segments since the oldest one kept)\n" +
		"30 3 * * 0 $COMPOSE exec -T postgres pg_basebackup -U postgres -D - -Ft -X none -c fast " +
		"| gzip | age -R deploy/compose/.state/backup-recipients.txt >/var/backups/aiyori/base-$(date +\\%F).tar.gz.age\n"
	otherJobs = "MAILTO=ops@example.org\n0 * * * * /usr/local/bin/other-job\n"
)

// scheduleHost is a host whose tools are the release shims, an id that
// names uid (empty: the caller's), and a systemctl that logs its calls to
// bin/systemctl.log. systemd counts as running when withSystemd is set.
func scheduleHost(t *testing.T, uid string, withSystemd bool) (string, string, []string) {
	t.Helper()
	_, host := newHost(t, "NOW")
	bin := releaseShims(t, "", nil)
	writeScript(t, filepath.Join(bin, "id"), `[ "$1" = -u ] && [ -n "$ID_U" ] && { echo "$ID_U"; exit; }
exec /usr/bin/id "$@"
`)
	writeScript(t, filepath.Join(bin, "systemctl"), `echo "$*" >>"$(dirname "$0")/systemctl.log"
`)
	env := append(hostEnv(bin), "ID_U="+uid)
	if withSystemd {
		if err := os.MkdirAll(filepath.Join(bin, "systemd-running"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(bin, "units"), 0o750); err != nil {
			t.Fatal(err)
		}
		env = append(env, "AIYORI_SYSTEMD_RUN="+filepath.Join(bin, "systemd-running"))
	}
	return host, bin, env
}

func schedule(t *testing.T, host string, env []string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), filepath.Join(host, "schedule.sh"), args...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// An operator who runs Compose without root gets the schedule as a block
// in their own crontab. The line the old instructions had them add is
// replaced, its copy destination kept in .env, their other jobs stay, and
// a second run changes nothing: no second backup, no manual cleanup.
func TestScheduleReplacesTheHandMadeCrontabLine(t *testing.T) {
	host, bin, env := scheduleHost(t, "1000", true)
	writeFile(t, filepath.Join(bin, "crontabs", "self"), otherJobs+handBackup+handAudit)
	writeFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org")
	writeFile(t, filepath.Join(host, ".state", "metrics", "schedule.prom"), "aiyori_backup_scheduled_timestamp_seconds 1000\n")

	out, err := schedule(t, host, env, "install")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	tab := readFile(t, filepath.Join(bin, "crontabs", "self"))
	if !strings.HasPrefix(tab, otherJobs+"# BEGIN aiyori schedule") || strings.Contains(tab, "/var/backups/aiyori/") ||
		strings.Contains(tab, "deploy/compose/deploy.sh audit") || strings.Contains(tab, "run wal") {
		t.Errorf("crontab:\n%s\nwant the other jobs and the schedule, without the hand-made lines", tab)
	}
	scheduled(t, bin, host)
	if _, err := os.Stat(filepath.Join(bin, "systemctl.log")); err == nil {
		t.Error("an operator without root changed systemd")
	}
	assertFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org\nBACKUP_COPY_TO=backup-host:aiyori/\n")
	// The first schedule's time stays: the alert counts from it.
	mark := readFile(t, filepath.Join(host, ".state", "metrics", "schedule.prom"))
	if !strings.Contains(mark, "\naiyori_backup_scheduled_timestamp_seconds 1000\n") ||
		!strings.Contains(mark, "\naiyori_backup_scheduled_max_age_seconds 93600\n") {
		t.Errorf("schedule.prom:\n%s\nwant the first time and 26 hours", mark)
	}

	out, err = schedule(t, host, env, "install")
	if err != nil || strings.Contains(out, "updated the crontab") {
		t.Fatalf("second install: %v\n%s", err, out)
	}
	assertFile(t, filepath.Join(bin, "crontabs", "self"), tab)
	assertFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org\nBACKUP_COPY_TO=backup-host:aiyori/\n")
}

// Run as root on a host with systemd, the schedule is a set of aiyori-*
// timers with their services, root's and readable by all; root's crontab
// and the one of the user who called sudo lose the hand-made lines. The
// WAL lines turn the WAL jobs on with their destination; without
// WAL_ARCHIVE_TO the WAL timers go again.
func TestScheduleInstallsSystemdTimersAsRoot(t *testing.T) {
	host, bin, env := scheduleHost(t, "0", true)
	env = append(env, "SUDO_USER=ada")
	units := filepath.Join(bin, "units")
	writeFile(t, filepath.Join(bin, "crontabs", "self"), handBackup+handWAL)
	writeFile(t, filepath.Join(bin, "crontabs", "ada"), otherJobs+handBackup)
	writeFile(t, filepath.Join(host, ".env"), "BACKUP_TIME=04:40\n")

	out, err := schedule(t, host, env, "install")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	assertFile(t, filepath.Join(bin, "crontabs", "self"), "\n")
	assertFile(t, filepath.Join(bin, "crontabs", "ada"), otherJobs)
	assertFile(t, filepath.Join(host, ".env"), "BACKUP_TIME=04:40\nBACKUP_COPY_TO=backup-host:aiyori/\nWAL_ARCHIVE_TO=backup-host:aiyori-wal/\n")
	for _, job := range []string{"backup", "audit", "wal", "base"} {
		service := readFile(t, filepath.Join(units, "aiyori-"+job+".service"))
		if !strings.Contains(service, "\nExecStart="+physical(t, host)+"/schedule.sh run "+job+"\n") {
			t.Errorf("aiyori-%s.service:\n%s", job, service)
		}
		info, err := os.Stat(filepath.Join(units, "aiyori-"+job+".timer"))
		if err != nil || info.Mode().Perm() != 0o644 {
			t.Errorf("aiyori-%s.timer: %v, %v; want mode 0644", job, info, err)
		}
	}
	timer := readFile(t, filepath.Join(units, "aiyori-backup.timer"))
	for _, want := range []string{"\nOnCalendar=*-*-* 04:40:00\n", "\nRandomizedDelaySec=30min\n", "\nPersistent=true\n", "\nWantedBy=timers.target"} {
		if !strings.Contains(timer, want) {
			t.Errorf("aiyori-backup.timer:\n%s\nwant %q", timer, want)
		}
	}
	calls := readFile(t, filepath.Join(bin, "systemctl.log"))
	if strings.Count(calls, "daemon-reload") != 1 || !strings.Contains(calls, "enable aiyori-backup.timer aiyori-audit.timer aiyori-wal.timer aiyori-base.timer") {
		t.Errorf("systemctl calls:\n%s", calls)
	}

	out, err = schedule(t, host, env, "install")
	if err != nil {
		t.Fatalf("second install: %v\n%s", err, out)
	}
	assertFile(t, filepath.Join(units, "aiyori-backup.timer"), timer)
	if again := readFile(t, filepath.Join(bin, "systemctl.log")); strings.Count(again, "daemon-reload") != 1 {
		t.Errorf("an unchanged schedule reloaded systemd:\n%s", again)
	}

	writeFile(t, filepath.Join(host, ".env"), "BACKUP_TIME=04:40\nBACKUP_COPY_TO=backup-host:aiyori/\n")
	out, err = schedule(t, host, env, "install")
	if err != nil {
		t.Fatalf("install without WAL: %v\n%s", err, out)
	}
	for _, unit := range []string{"aiyori-wal.timer", "aiyori-wal.service", "aiyori-base.timer"} {
		if _, err := os.Stat(filepath.Join(units, unit)); !os.IsNotExist(err) {
			t.Errorf("%s stays without WAL_ARCHIVE_TO: %v", unit, err)
		}
	}
}

// A root job must not run or read what another user can change: as root,
// a deploy/ with any directory or file others may write, or a directory
// above it they may write, gets no schedule, only the mark that lets
// BackupTooOld fire; and a root run on such a tree refuses before it
// backs up.
func TestScheduleRefusesAWritableTreeAsRoot(t *testing.T) {
	for name, writable := range map[string]func(root, host string) (string, os.FileMode){
		"a directory of deploy/":           func(_, host string) (string, os.FileMode) { return host, 0o770 },
		"a file read by Compose":           func(_, host string) (string, os.FileMode) { return filepath.Join(host, ".env"), 0o602 },
		"a file sourced by deploy.sh":      func(_, host string) (string, os.FileMode) { return filepath.Join(host, "..", "upgrade.sh"), 0o620 },
		"the directory that holds deploy/": func(root, _ string) (string, os.FileMode) { return filepath.Dir(root), 0o770 },
	} {
		t.Run(name, func(t *testing.T) {
			host, bin, env := scheduleHost(t, "0", true)
			writeFile(t, filepath.Join(host, ".env"), "BACKUP_ROOT="+filepath.Join(t.TempDir(), "backups")+"\n")
			path, mode := writable(filepath.Dir(filepath.Dir(host)), host)
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
			}
			out, err := schedule(t, host, env, "install")
			if err == nil || !strings.Contains(out, "is not root's alone") {
				t.Fatalf("install: %v\n%s", err, out)
			}
			if entries, _ := os.ReadDir(filepath.Join(bin, "units")); len(entries) != 0 {
				t.Errorf("units written: %v", entries)
			}
			if _, err := os.Stat(filepath.Join(host, ".state", "metrics", "schedule.prom")); err != nil {
				t.Errorf("no mark: %v", err)
			}
			out, err = schedule(t, host, env, "run", "backup")
			if err == nil || !strings.Contains(out, "is not root's alone") {
				t.Errorf("run backup: %v\n%s", err, out)
			}
		})
	}
}

// A host reached through a symlink is checked where its files really
// lie: a root-owned link to a tree under a directory others may write
// does not pass for the link's own safe parent. And a symlink inside
// deploy/ is refused, since its target escapes the check.
func TestScheduleChecksThePhysicalTreeAsRoot(t *testing.T) {
	t.Run("an install path through a symlink", func(t *testing.T) {
		host, bin, env := scheduleHost(t, "0", true)
		root := filepath.Dir(filepath.Dir(host))
		if err := os.Chmod(filepath.Dir(root), 0o770); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(t.TempDir(), "aiyori")
		if err := os.Symlink(root, link); err != nil {
			t.Fatal(err)
		}
		out, err := schedule(t, filepath.Join(link, "deploy", "compose"), env, "install")
		if err == nil || !strings.Contains(out, physical(t, filepath.Dir(root))+" is not root's alone") {
			t.Fatalf("install through %s: %v\n%s", link, err, out)
		}
		if entries, _ := os.ReadDir(filepath.Join(bin, "units")); len(entries) != 0 {
			t.Errorf("units written: %v", entries)
		}
	})
	t.Run("a symlink in deploy/", func(t *testing.T) {
		host, _, env := scheduleHost(t, "0", true)
		if err := os.Symlink(t.TempDir(), filepath.Join(host, "prometheus")); err != nil {
			t.Fatal(err)
		}
		out, err := schedule(t, host, env, "install")
		if err == nil || !strings.Contains(out, "prometheus is not root's alone") {
			t.Fatalf("install: %v\n%s", err, out)
		}
	})
}

// The daily run removes old entries in BACKUP_ROOT, so it must be a
// directory of its own: a system directory, a home directory, the host's
// tree (also through a symlink) or a relative path is refused before
// anything is backed up or removed.
func TestScheduledBackupRefusesASharedBackupRoot(t *testing.T) {
	host, _, env := scheduleHost(t, "", false)
	// A link elsewhere that leads into the host's tree.
	link := filepath.Join(t.TempDir(), "backups")
	if err := os.Symlink(filepath.Dir(host), link); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"/", "backups", "/etc", "/etc/aiyori", "/usr/local/backups", "/var/backups", "/var/lib/docker/volumes",
		"/home/ada", "/root", "/opt", "/var/backups/../../etc", filepath.Dir(host), link} {
		writeFile(t, filepath.Join(host, ".env"), "BACKUP_ROOT="+dir+"\n")
		out, err := schedule(t, host, env, "run", "backup")
		if err == nil || !strings.Contains(out, "BACKUP_ROOT is") {
			t.Errorf("BACKUP_ROOT=%s: %v\n%s", dir, err, out)
		}
	}
}

// The daily run backs up into a new directory of the day, copies the
// backups to BACKUP_COPY_TO and removes the backups older than
// BACKUP_KEEP_DAYS, and nothing else it finds there.
func TestScheduledBackupCopiesAndPrunes(t *testing.T) {
	host, bin, env := scheduleHost(t, "", false)
	backups := filepath.Join(t.TempDir(), "backups")
	writeFile(t, filepath.Join(host, ".env"), "BACKUP_ROOT="+backups+"\nBACKUP_COPY_TO=backup-host:aiyori/\nBACKUP_KEEP_DAYS=7\n")
	writeScript(t, filepath.Join(bin, "rsync"), `echo "$*" >>"$(dirname "$0")/rsync.log"
`)
	old, base, recent, notes := filepath.Join(backups, "2026-01-01-before-v0.4.2"), filepath.Join(backups, "base-2026-01-04.tar.gz.age"),
		filepath.Join(backups, "2026-02-01"), filepath.Join(backups, "notes")
	for path, age := range map[string]time.Duration{old: 9 * 24 * time.Hour, base: 9 * 24 * time.Hour, recent: 2 * 24 * time.Hour, notes: 90 * 24 * time.Hour} {
		writeFile(t, filepath.Join(path, "SHA256SUMS"), "")
		at := time.Now().Add(-age)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}

	out, err := schedule(t, host, env, "run", "backup")
	if err != nil {
		t.Fatalf("run backup: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(backups, time.Now().Format(time.DateOnly), "database.dump")); err != nil {
		t.Errorf("no backup of the day: %v", err)
	}
	for _, gone := range []string{old, base} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("a backup older than 7 days stays: %v", err)
		}
	}
	for _, kept := range []string{recent, notes} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s went: %v", kept, err)
		}
	}
	assertFile(t, filepath.Join(bin, "rsync.log"), "-a --delete "+backups+"/ backup-host:aiyori/\n")
}

// A daily backup waits while a release holds the host's lock, and gives
// up after AIYORI_LOCK_WAIT seconds without backing up.
func TestScheduledBackupWaitsForARelease(t *testing.T) {
	if _, err := exec.LookPath("/usr/bin/flock"); err != nil {
		t.Skip("no flock(1) on this machine; hosts have it (util-linux)")
	}
	host, _, env := scheduleHost(t, "", false)
	backups := filepath.Join(t.TempDir(), "backups")
	writeFile(t, filepath.Join(host, ".env"), "BACKUP_ROOT="+backups+"\n")
	writeFile(t, filepath.Join(host, ".state", "lock"), "")
	lock, err := os.OpenFile(filepath.Join(host, ".state", "lock"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Close() })
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}

	out, err := schedule(t, host, append(env, "AIYORI_LOCK_WAIT=0"), "run", "backup")
	if err == nil || !strings.Contains(out, "another deploy.sh or backup.sh still runs") {
		t.Fatalf("run backup during a release: %v\n%s", err, out)
	}
	if _, err := os.Stat(backups); !os.IsNotExist(err) {
		t.Errorf("backed up during a release: %v", err)
	}
}
