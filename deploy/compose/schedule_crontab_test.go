// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"path/filepath"
	"strings"
	"testing"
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

// An operator who runs Compose without root gets the schedule as a block
// in their own crontab. The documented lines of this host are replaced,
// what they named kept in .env, the other jobs and another instance's
// line stay, and a second run changes nothing.
func TestScheduleReplacesTheHandMadeCrontabLine(t *testing.T) {
	t.Parallel()
	host, root, bin, env := scheduleHost(t, "1000", true)
	other := "15 3 * * * cd " + anotherInstance(t) + " && deploy/compose/backup.sh /var/backups/aiyori/$(date +\\%F)\n"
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
	t.Parallel()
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
	t.Parallel()
	host, _, bin, env := scheduleHost(t, "1000", false)
	writeFile(t, filepath.Join(bin, "crontabs", "self"), otherJobs)

	out, err := schedule(t, host, append(env, "CRONTAB_FAIL=cannot open the spool"), "install")
	if err == nil || !strings.Contains(out, "could not read the crontab") {
		t.Fatalf("install: %v\n%s", err, out)
	}
	assertFile(t, filepath.Join(bin, "crontabs", "self"), otherJobs)
}

// anotherInstance is the directory of another Aiyori instance on the host,
// one that holds its own deploy/compose/backup.sh.
func anotherInstance(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "other")
	writeScript(t, filepath.Join(dir, "deploy", "compose", "backup.sh"), ":\n")
	return dir
}

// A line that runs this host's backup.sh in any form the schedule does
// not know, wrapped or relative, stays, and the schedule leaves the daily
// backup to it: a second backup would take the day's directory first and
// stop that line before its copy off the host. Only a line that clearly
// runs another instance's backup.sh does not count.
func TestScheduleLeavesTheBackupToAnyLineOfThisHost(t *testing.T) {
	t.Parallel()
	forms := map[string]func(root string) string{
		"nice": func(root string) string {
			return "cd " + root + " && nice deploy/compose/backup.sh /var/backups/aiyori/x"
		},
		"flock": func(root string) string {
			return "flock /tmp/b " + root + "/deploy/compose/backup.sh /var/backups/aiyori/x"
		},
		"timeout": func(root string) string {
			return "timeout 3h " + root + "/deploy/compose/backup.sh /var/backups/aiyori/x"
		},
		"bash -c": func(root string) string {
			return "bash -c 'cd " + root + " && deploy/compose/backup.sh /var/backups/aiyori/x'"
		},
		"./ path":  func(root string) string { return "cd " + root + " && ./deploy/compose/backup.sh /var/backups/aiyori/x" },
		"no place": func(string) string { return "deploy/compose/backup.sh /var/backups/aiyori/x" },
	}
	for name, form := range forms {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			host, root, bin, env := scheduleHost(t, "1000", false)
			line := "15 3 * * * " + form(root) + "\n"
			writeFile(t, filepath.Join(bin, "crontabs", "self"), line)
			out, err := schedule(t, host, env, "install")
			if err != nil || !strings.Contains(out, "the schedule leaves the daily backup to it") {
				t.Fatalf("install: %v\n%s", err, out)
			}
			tab := readFile(t, filepath.Join(bin, "crontabs", "self"))
			if !strings.HasPrefix(tab, line) || strings.Contains(tab, "run backup") {
				t.Errorf("crontab:\n%s\nwant the line kept and no scheduled backup", tab)
			}
		})
	}
	t.Run("another instance", func(t *testing.T) {
		t.Parallel()
		host, _, bin, env := scheduleHost(t, "1000", false)
		line := "15 3 * * * nice " + anotherInstance(t) + "/deploy/compose/backup.sh /var/backups/other/x\n"
		writeFile(t, filepath.Join(bin, "crontabs", "self"), line)
		out, err := schedule(t, host, env, "install")
		if err != nil || strings.Contains(out, "leaves the daily backup") {
			t.Fatalf("install: %v\n%s", err, out)
		}
		if tab := readFile(t, filepath.Join(bin, "crontabs", "self")); !strings.HasPrefix(tab, line) || !strings.Contains(tab, "run backup") {
			t.Errorf("crontab:\n%s\nwant the other instance's line and this host's backup", tab)
		}
	})
}
