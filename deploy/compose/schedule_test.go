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

const otherJobs = "MAILTO=ops@example.org\n0 * * * * /usr/local/bin/other-job\n"

// handBackup is the daily line the operations manual up to 0.4.3 had the
// operator add, with its comment, as run from root (cd root &&) and with
// the given assignments before it.
func handBackup(root, assignments string) string {
	return "# crontab of the operator who runs Compose, in the directory that holds deploy/\n" +
		"15 3 * * * cd " + root + " && " + assignments + "deploy/compose/backup.sh /var/backups/aiyori/$(date +\\%F) && " +
		"rsync -a --delete /var/backups/aiyori/ backup-host:aiyori/ && " +
		"find /var/backups/aiyori -mindepth 1 -maxdepth 1 -mtime +14 -exec rm -rf {} +\n"
}

func handAudit(root string) string {
	return "0 4 1 * * cd " + root + " && deploy/compose/deploy.sh audit\n"
}

// handWAL are the manual's two WAL lines with their comments.
func handWAL(root string) string {
	return "# every 5 minutes: encrypt the archived segments older than a minute (cp may still write a newer one), then move them off the host\n" +
		"*/5 * * * * cd /var/lib/docker/volumes/aiyori_postgres/_data/wal-archive && " +
		"find . -type f -mmin +1 ! -name '*.age' " +
		"-exec sh -c 'age -R " + root + "/deploy/compose/.state/backup-recipients.txt -o \"$1.age\" \"$1\" && rm \"$1\"' _ {} \\; && " +
		"rsync -a --remove-source-files --include '*.age' --exclude '*' ./ backup-host:aiyori-wal/\n" +
		"# weekly: a base backup the segments replay onto (keep the segments since the oldest one kept)\n" +
		"30 3 * * 0 cd " + root + " && $COMPOSE exec -T postgres pg_basebackup -U postgres -D - -Ft -X none -c fast " +
		"| gzip | age -R deploy/compose/.state/backup-recipients.txt >/var/backups/aiyori/base-$(date +\\%F).tar.gz.age\n"
}

// scheduleHost is a host whose tools are the release shims, an id that
// names uid (empty: the caller's), and a systemctl that logs its calls to
// bin/systemctl.log. systemd counts as running when withSystemd is set.
// It returns the host's deploy/compose, the directory that holds its
// deploy/, the tools and the environment.
func scheduleHost(t *testing.T, uid string, withSystemd bool) (string, string, string, []string) {
	t.Helper()
	root, host := newHost(t, "NOW")
	bin := releaseShims(t, "", nil)
	writeScript(t, filepath.Join(bin, "id"), `[ "$1" = -u ] && [ -n "${ID_U:-}" ] && { echo "$ID_U"; exit; }
exec /usr/bin/id "$@"
`)
	writeScript(t, filepath.Join(bin, "systemctl"), `echo "$*" >>"$(dirname "$0")/systemctl.log"
`)
	writeScript(t, filepath.Join(bin, "rsync"), `echo "$*" >>"$(dirname "$0")/rsync.log"
[ -z "${RSYNC_FAIL:-}" ] || exit 23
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
	return host, root, bin, env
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

func absent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("%s exists: %v", path, err)
	}
}

func noUnits(t *testing.T, bin string) {
	t.Helper()
	if entries, _ := os.ReadDir(filepath.Join(bin, "units")); len(entries) != 0 {
		t.Errorf("units written: %v", entries)
	}
}

// An operator who runs Compose without root gets the schedule as a block
// in their own crontab. The documented lines of this host are replaced,
// what they named kept in .env, the other jobs and another instance's
// line stay, and a second run changes nothing.
func TestScheduleReplacesTheHandMadeCrontabLine(t *testing.T) {
	host, root, bin, env := scheduleHost(t, "1000", true)
	other := "15 3 * * * cd /srv/other && deploy/compose/backup.sh /var/backups/aiyori/$(date +\\%F)\n"
	writeFile(t, filepath.Join(bin, "crontabs", "self"), otherJobs+handBackup(root, "BACKUP_UNENCRYPTED=yes ")+handAudit(root)+other)
	writeFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org")
	writeFile(t, filepath.Join(host, ".state", "metrics", "schedule.prom"), "aiyori_backup_scheduled_timestamp_seconds 1000\n")

	out, err := schedule(t, host, env, "install")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	tab := readFile(t, filepath.Join(bin, "crontabs", "self"))
	if !strings.HasPrefix(tab, otherJobs+other+"# BEGIN aiyori schedule") || strings.Contains(tab, "deploy/compose/deploy.sh audit") ||
		strings.Contains(tab, "# crontab of the operator") || strings.Contains(tab, "run wal") {
		t.Errorf("crontab:\n%s\nwant the other jobs, the other instance's line and the schedule", tab)
	}
	scheduled(t, bin, host)
	absent(t, filepath.Join(bin, "systemctl.log"))
	want := "PUBLIC_HOST=chat.example.org\nBACKUP_COPY_TO=backup-host:aiyori/\nBACKUP_UNENCRYPTED=yes\n"
	assertFile(t, filepath.Join(host, ".env"), want)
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
	assertFile(t, filepath.Join(host, ".env"), want)
}

// A line that backs up this host in a shape the schedule does not know
// (here an rsync over another SSH port) stays with its copy off the host:
// the schedule leaves the daily backup to it and names it, installing
// only the rest.
func TestScheduleKeepsABackupLineOfAnotherShape(t *testing.T) {
	host, root, bin, env := scheduleHost(t, "1000", false)
	line := "15 3 * * * cd " + root + " && deploy/compose/backup.sh /var/backups/aiyori/$(date +\\%F) && " +
		"rsync -az --delete -e 'ssh -p 2222' /var/backups/aiyori/ backup-host:aiyori/\n"
	writeFile(t, filepath.Join(bin, "crontabs", "self"), line)
	writeFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org\n")

	out, err := schedule(t, host, env, "install")
	if err != nil || !strings.Contains(out, "the schedule leaves the daily backup to it") {
		t.Fatalf("install: %v\n%s", err, out)
	}
	tab := readFile(t, filepath.Join(bin, "crontabs", "self"))
	if !strings.HasPrefix(tab, line+"# BEGIN aiyori schedule") || strings.Contains(tab, "run backup") || !strings.Contains(tab, "run audit") {
		t.Errorf("crontab:\n%s\nwant the line kept and the schedule without the backup", tab)
	}
	assertFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org\n")
}

// A crontab that cannot be read is not taken for an empty one: the
// install stops before it writes over it.
func TestScheduleStopsOnAnUnreadableCrontab(t *testing.T) {
	host, _, bin, env := scheduleHost(t, "1000", false)
	writeFile(t, filepath.Join(bin, "crontabs", "self"), otherJobs)

	out, err := schedule(t, host, append(env, "CRONTAB_FAIL=cannot open the spool"), "install")
	if err == nil || !strings.Contains(out, "could not read the crontab") {
		t.Fatalf("install: %v\n%s", err, out)
	}
	assertFile(t, filepath.Join(bin, "crontabs", "self"), otherJobs)
}

// Run as root on a host with systemd, the schedule is a set of aiyori-*
// timers with their services, root's and readable by all; root's crontab
// and the one of the user who called sudo lose the documented lines. The
// WAL lines turn the WAL jobs on with their destination; without
// WAL_ARCHIVE_TO the WAL timers go again.
func TestScheduleInstallsSystemdTimersAsRoot(t *testing.T) {
	host, root, bin, env := scheduleHost(t, "0", true)
	env = append(env, "SUDO_USER=ada")
	units := filepath.Join(bin, "units")
	backups := "BACKUP_ROOT=" + filepath.Join(t.TempDir(), "backups") + "\n"
	writeFile(t, filepath.Join(bin, "crontabs", "self"), handBackup(root, "")+handWAL(root))
	writeFile(t, filepath.Join(bin, "crontabs", "ada"), otherJobs+handBackup(root, ""))
	writeFile(t, filepath.Join(host, ".env"), backups+"BACKUP_TIME=04:40\n")

	out, err := schedule(t, host, env, "install")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	assertFile(t, filepath.Join(bin, "crontabs", "self"), "\n")
	assertFile(t, filepath.Join(bin, "crontabs", "ada"), otherJobs)
	assertFile(t, filepath.Join(host, ".env"), backups+"BACKUP_TIME=04:40\nBACKUP_COPY_TO=backup-host:aiyori/\nWAL_ARCHIVE_TO=backup-host:aiyori-wal/\n")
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

	writeFile(t, filepath.Join(host, ".env"), backups+"BACKUP_TIME=04:40\nBACKUP_COPY_TO=backup-host:aiyori/\n")
	out, err = schedule(t, host, env, "install")
	if err != nil {
		t.Fatalf("install without WAL: %v\n%s", err, out)
	}
	for _, unit := range []string{"aiyori-wal.timer", "aiyori-wal.service", "aiyori-base.timer"} {
		absent(t, filepath.Join(units, unit))
	}
}

// As root the schedule accepts an entry its own group may write when
// root and root's group own it (how bundles up to 0.4.3 unpacked:
// root:root 0664 and 0775), since no one else could have written it, and
// leaves it as it is. An entry others may write, or another group, may
// have been changed: it is named, refused and not repaired, and a root
// run refuses too.
func TestScheduleChecksALooseTreeAsRoot(t *testing.T) {
	t.Run("root's own group", func(t *testing.T) {
		host, root, bin, env := scheduleHost(t, "0", true)
		writeFile(t, filepath.Join(host, ".env"), "BACKUP_ROOT="+filepath.Join(t.TempDir(), "backups")+"\n")
		chmod(t, host, 0o775)
		chmod(t, filepath.Join(root, "deploy", "upgrade.sh"), 0o664)
		out, err := schedule(t, host, env, "install")
		if err != nil {
			t.Fatalf("install: %v\n%s", err, out)
		}
		if _, err := os.Stat(filepath.Join(bin, "units", "aiyori-backup.timer")); err != nil {
			t.Errorf("no timer: %v", err)
		}
		assertMode(t, filepath.Join(root, "deploy", "upgrade.sh"), 0o664)
	})
	refused := map[string]func(t *testing.T, path string){
		"writable for others": func(t *testing.T, path string) { chmod(t, path, 0o666) },
		"writable for another group": func(t *testing.T, path string) {
			gid := otherGroup(t)
			if err := os.Chown(path, -1, gid); err != nil {
				t.Fatal(err)
			}
			chmod(t, path, 0o664)
		},
	}
	for name, loosen := range refused {
		t.Run(name, func(t *testing.T) {
			host, root, bin, env := scheduleHost(t, "0", true)
			writeFile(t, filepath.Join(host, ".env"), "BACKUP_ROOT="+filepath.Join(t.TempDir(), "backups")+"\n")
			upgrade := filepath.Join(root, "deploy", "upgrade.sh")
			loosen(t, upgrade)
			before, err := os.Stat(upgrade)
			if err != nil {
				t.Fatal(err)
			}
			out, err := schedule(t, host, env, "install")
			if err == nil || !strings.Contains(out, "check these against the release") || !strings.Contains(out, physical(t, upgrade)) {
				t.Fatalf("install: %v\n%s", err, out)
			}
			noUnits(t, bin)
			assertMode(t, upgrade, before.Mode().Perm())
			out, err = schedule(t, host, env, "run", "backup")
			if err == nil || !strings.Contains(out, physical(t, upgrade)) {
				t.Errorf("run backup: %v\n%s", err, out)
			}
		})
	}
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != want {
		t.Errorf("%s: %v, %v; want mode %o", path, info, err, want)
	}
}

// otherGroup is a group of this user other than its own, to chown to.
func otherGroup(t *testing.T) int {
	t.Helper()
	groups, err := os.Getgroups()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range groups {
		if g != os.Getegid() {
			return g
		}
	}
	t.Skip("this user is in no second group")
	return 0
}

// Refused as well: a directory above deploy/ others may write (sticky
// ones aside), a deploy/ reached through a symlink whose real parent
// others may write, a symlink inside deploy/, and a schedule.sh that does
// not lie in a deploy/ tree. A refused install leaves the mark that lets BackupTooOld
// fire, and a refused run does not back up.
func TestScheduleRefusesAnUnsafeTreeAsRoot(t *testing.T) {
	cases := map[string]func(t *testing.T, root, host string) (string, string){
		"a writable directory above deploy/": func(t *testing.T, root, host string) (string, string) {
			chmod(t, filepath.Dir(root), 0o770)
			return host, physical(t, filepath.Dir(root)) + " is not root's alone"
		},
		"an install path through a symlink": func(t *testing.T, root, _ string) (string, string) {
			chmod(t, filepath.Dir(root), 0o770)
			link := filepath.Join(t.TempDir(), "aiyori")
			if err := os.Symlink(root, link); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(link, "deploy", "compose"), physical(t, filepath.Dir(root)) + " is not root's alone"
		},
		"a symlink in deploy/": func(t *testing.T, _, host string) (string, string) {
			if err := os.Symlink(t.TempDir(), filepath.Join(host, "prometheus")); err != nil {
				t.Fatal(err)
			}
			return host, "deploy/compose/prometheus\n"
		},
		"a tree not named deploy/": func(t *testing.T, root, _ string) (string, string) {
			if err := os.Rename(filepath.Join(root, "deploy"), filepath.Join(root, "other")); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(root, "other", "compose"), "does not lie in a deploy/ tree"
		},
	}
	for name, unsafe := range cases {
		t.Run(name, func(t *testing.T) {
			host, root, bin, env := scheduleHost(t, "0", true)
			writeFile(t, filepath.Join(host, ".env"), "BACKUP_ROOT="+filepath.Join(t.TempDir(), "backups")+"\n")
			at, want := unsafe(t, root, host)
			out, err := schedule(t, at, env, "install")
			if err == nil || !strings.Contains(out, want) {
				t.Fatalf("install: %v\n%s\nwant %q", err, out, want)
			}
			noUnits(t, bin)
			out, err = schedule(t, at, env, "run", "backup")
			if err == nil || !strings.Contains(out, want) {
				t.Errorf("run backup: %v\n%s", err, out)
			}
		})
	}
}

func chmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// The daily run removes old entries in BACKUP_ROOT, so it must be a
// directory of its own: a system directory, a home directory, the host's
// tree (also through a symlink), a symlink or a relative path is refused
// before anything is backed up or removed.
func TestScheduledBackupRefusesASharedBackupRoot(t *testing.T) {
	host, _, _, env := scheduleHost(t, "", false)
	into := filepath.Join(t.TempDir(), "into-the-tree")
	if err := os.Symlink(filepath.Dir(host), into); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "backups")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"/", "backups", "/etc", "/etc/aiyori", "/usr/local/backups", "/var/backups", "/var/lib/docker/volumes",
		"/home/ada", "/root", "/opt", "/var/backups/../../etc", filepath.Dir(host), into + "/backups", link} {
		writeFile(t, filepath.Join(host, ".env"), "BACKUP_ROOT="+dir+"\n")
		out, err := schedule(t, host, env, "run", "backup")
		if err == nil || !strings.Contains(out, "BACKUP_ROOT") {
			t.Errorf("BACKUP_ROOT=%s: %v\n%s", dir, err, out)
		}
	}
}

// As root, BACKUP_ROOT and the directories above it are root's alone, as
// deploy/ is: no one else can swap it for a link before the removal.
func TestScheduledBackupRefusesAWritableBackupRootAsRoot(t *testing.T) {
	for name, writable := range map[string]func(dir string) string{
		"BACKUP_ROOT":          func(dir string) string { return dir },
		"a directory above it": func(dir string) string { return filepath.Dir(dir) },
	} {
		t.Run(name, func(t *testing.T) {
			host, _, _, env := scheduleHost(t, "0", false)
			backups := filepath.Join(t.TempDir(), "parent", "backups")
			if err := os.MkdirAll(backups, 0o750); err != nil {
				t.Fatal(err)
			}
			chmod(t, writable(backups), 0o770)
			writeFile(t, filepath.Join(host, ".env"), "BACKUP_ROOT="+backups+"\n")
			out, err := schedule(t, host, env, "run", "backup")
			if err == nil || !strings.Contains(out, "is not root's alone") {
				t.Fatalf("run backup: %v\n%s", err, out)
			}
			absent(t, filepath.Join(backups, time.Now().Format(time.DateOnly)))
		})
	}
}

// oldBackups writes backups of the ages given into dir, and notes, which
// is no backup.
func oldBackups(t *testing.T, dir string) (gone, kept []string) {
	t.Helper()
	ages := map[string]time.Duration{
		"2026-01-01-before-v0.4.2": 9 * 24 * time.Hour, "base-2026-01-04.tar.gz.age": 9 * 24 * time.Hour,
		"2026-02-01": 2 * 24 * time.Hour, "notes": 90 * 24 * time.Hour,
	}
	for name, age := range ages {
		path := filepath.Join(dir, name)
		writeFile(t, filepath.Join(path, "SHA256SUMS"), "")
		at := time.Now().Add(-age)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		if age == 9*24*time.Hour {
			gone = append(gone, path)
		} else {
			kept = append(kept, path)
		}
	}
	return gone, kept
}

// The daily run backs up into a new directory of the day where
// BACKUP_ROOT really lies, copies the backups to BACKUP_COPY_TO, records
// the copy, and removes the backups older than BACKUP_KEEP_DAYS and
// nothing else it finds there.
func TestScheduledBackupCopiesAndPrunes(t *testing.T) {
	host, _, bin, env := scheduleHost(t, "", false)
	real := filepath.Join(t.TempDir(), "real")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.MkdirAll(filepath.Join(real, "backups"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	backups := physical(t, filepath.Join(real, "backups"))
	writeFile(t, filepath.Join(host, ".env"), "BACKUP_ROOT="+link+"/backups\nBACKUP_COPY_TO=backup-host:aiyori/\nBACKUP_KEEP_DAYS=7\n")
	gone, kept := oldBackups(t, backups)

	out, err := schedule(t, host, env, "run", "backup")
	if err != nil {
		t.Fatalf("run backup: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(backups, time.Now().Format(time.DateOnly), "database.dump")); err != nil {
		t.Errorf("no backup of the day: %v", err)
	}
	for _, path := range gone {
		absent(t, path)
	}
	for _, path := range kept {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s went: %v", path, err)
		}
	}
	assertFile(t, filepath.Join(bin, "rsync.log"), "-a --delete "+backups+"/ backup-host:aiyori/\n")
	copied := readFile(t, filepath.Join(host, ".state", "metrics", "backup-copy.prom"))
	if !strings.Contains(copied, "\naiyori_backup_copy_last_success_timestamp_seconds ") {
		t.Errorf("backup-copy.prom:\n%s", copied)
	}
}

// A copy that fails still prunes, keeps the time of the last copy that
// succeeded for BackupCopyFailing, and fails the run.
func TestScheduledBackupFailsOnAFailedCopy(t *testing.T) {
	host, _, _, env := scheduleHost(t, "", false)
	backups := filepath.Join(t.TempDir(), "backups")
	writeFile(t, filepath.Join(host, ".env"), "BACKUP_ROOT="+backups+"\nBACKUP_COPY_TO=backup-host:aiyori/\nBACKUP_KEEP_DAYS=7\n")
	gone, _ := oldBackups(t, backups)
	record := filepath.Join(host, ".state", "metrics", "backup-copy.prom")
	writeFile(t, record, "aiyori_backup_copy_last_success_timestamp_seconds 1000\n")

	out, err := schedule(t, host, append(env, "RSYNC_FAIL=1"), "run", "backup")
	if err == nil || !strings.Contains(out, "the copy to backup-host:aiyori/ failed (rsync status 23)") {
		t.Fatalf("run backup: %v\n%s", err, out)
	}
	for _, path := range gone {
		absent(t, path)
	}
	if got := readFile(t, record); !strings.Contains(got, "\naiyori_backup_copy_last_success_timestamp_seconds 1000\n") {
		t.Errorf("backup-copy.prom:\n%s\nwant the last copy that succeeded", got)
	}
}

// A daily backup waits while a release holds the host's lock, and gives
// up after AIYORI_LOCK_WAIT seconds without backing up.
func TestScheduledBackupWaitsForARelease(t *testing.T) {
	if _, err := exec.LookPath("/usr/bin/flock"); err != nil {
		t.Skip("no flock(1) on this machine; hosts have it (util-linux)")
	}
	host, _, _, env := scheduleHost(t, "", false)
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
	absent(t, backups)
}

// rollBackToABundle rolls a host back to a deploy/ bundle packed as git
// archive packs it by default (tar.umask 0002: files 0664, directories
// 0775) and unpacked by a tar that keeps those modes (as root's does;
// here under umask 0002), after leftover, a file of the host's tree that
// the bundle does not carry, got the mode given. It returns the host's
// root, its deploy/compose, its tools and the rollback's output.
func rollBackToABundle(t *testing.T, leftover os.FileMode) (string, string, string, string) {
	t.Helper()
	src := t.TempDir()
	hostTree(t, filepath.Join(src, "deploy", "compose"), "NEW")
	git := func(args ...string) {
		run(t, src, "git", append([]string{"-c", "user.name=Ada", "-c", "user.email=ada@example.org", "-c", "tar.umask=0002"}, args...)...)
	}
	git("init", "-q")
	git("add", "deploy")
	git("commit", "-q", "-m", "deploy")
	root, host := newHost(t, "OLD")
	backup := filepath.Join(root, "backup")
	writeFile(t, filepath.Join(host, ".env"), "BACKUP_ROOT="+filepath.Join(t.TempDir(), "backups")+"\n")
	writeFile(t, filepath.Join(backup, "images.env.previous"), imagesEnv("old"))
	git("archive", "--format=tar.gz", "-o", filepath.Join(backup, "deploy.previous.tar.gz"), "HEAD", "deploy")
	chmod(t, filepath.Join(root, "deploy", "OLD"), leftover)
	bin := releaseShims(t, "", nil)

	cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", `umask 0002 && exec env -u SHELLOPTS "$0" rollback "$1"`, filepath.Join(host, "deploy.sh"), backup)
	cmd.Env = hostEnv(bin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("rollback: %v\n%s", err, out)
	}
	assertFile(t, filepath.Join(root, "deploy", "NEW"), "NEW")
	writeScript(t, filepath.Join(bin, "id"), `[ "$1" = -u ] && { echo 0; exit; }
exec /usr/bin/id "$@"
`)
	writeScript(t, filepath.Join(bin, "systemctl"), ":\n")
	for _, dir := range []string{"systemd-running", "units"} {
		if err := os.MkdirAll(filepath.Join(bin, dir), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	return root, host, bin, string(out)
}

func rootInstall(t *testing.T, host, bin string) (string, error) {
	t.Helper()
	return schedule(t, host, append(hostEnv(bin), "AIYORI_SYSTEMD_RUN="+filepath.Join(bin, "systemd-running")), "install")
}

// unpack takes the group's write bit from the bundle's files and from a
// leftover that this user and its own group own, as a v0.4.3 host's
// root:root 0664 files: no one else could have written them. The tree
// lands without a write bit for group and others, and a root schedule
// installs on it.
func TestDeployUnpacksABundleARootScheduleAccepts(t *testing.T) {
	root, host, bin, _ := rollBackToABundle(t, 0o664)
	// Only what the bundle and the old tree hold; .env and .state are the
	// host's own.
	loose := run(t, root, "find", "deploy", "(", "-name", ".env", "-o", "-name", ".state", ")", "-prune",
		"-o", "!", "-type", "l", "(", "-perm", "-020", "-o", "-perm", "-002", ")", "-print")
	if loose != "" {
		t.Errorf("writable for group or others after unpack:\n%s", loose)
	}
	if out, err := rootInstall(t, host, bin); err != nil {
		t.Fatalf("root install on the unpacked bundle: %v\n%s", err, out)
	}
}

// A leftover others may write may have been changed: unpack names it and
// leaves it as it is, and a root schedule refuses the tree.
func TestDeployLeavesATamperableLeftoverToTheOperator(t *testing.T) {
	root, host, bin, out := rollBackToABundle(t, 0o666)
	leftover := filepath.Join(root, "deploy", "OLD")
	if !strings.Contains(out, "another user may have changed these") || !strings.Contains(out, "deploy/OLD") {
		t.Errorf("rollback did not name the leftover:\n%s", out)
	}
	assertMode(t, leftover, 0o666)
	install, err := rootInstall(t, host, bin)
	if err == nil || !strings.Contains(install, physical(t, leftover)) {
		t.Fatalf("root install: %v\n%s", err, install)
	}
	assertMode(t, leftover, 0o666)
}
