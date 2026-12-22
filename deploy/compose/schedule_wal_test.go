// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// walHost is a scheduleHost with a WAL archive at backup-host:aiyori-wal
// and BACKUP_KEEP_DAYS=7. Its rsync lists the archive as listing gives it
// (rsync's --list-only, times in UTC) and writes the names a prune
// deletes into bin/deleted. It returns the host, BACKUP_ROOT, the tools
// and the environment.
func walHost(t *testing.T, listing ...string) (string, string, string, []string) {
	t.Helper()
	host, _, bin, env := scheduleHost(t, "", false)
	backups := physical(t, t.TempDir())
	writeFile(t, filepath.Join(host, ".env"), "BACKUP_ROOT="+backups+"\nWAL_ARCHIVE_TO=backup-host:aiyori-wal\nBACKUP_KEEP_DAYS=7\n")
	writeFile(t, filepath.Join(bin, "listing"), strings.Join(listing, "\n")+"\n")
	writeScript(t, filepath.Join(bin, "rsync"), `d=$(dirname "$0")
echo "$*" >>"$d/rsync.log"
[ -z "${RSYNC_FAIL:-}" ] || exit 23
case " $* " in
*" --list-only "*) [ "$TZ" = UTC ] && cat "$d/listing" ;;
*" --delete-missing-args "*) for a; do case $a in --files-from=*) sed "s|^|/|" "${a#--files-from=}" >>"$d/deleted" ;; esac; done ;;
esac
`)
	return host, backups, bin, env
}

// listed is a line of rsync --list-only for a file (mode "-") or a
// directory ("d") of that age.
func listed(mode, name string, age time.Duration) string {
	return mode + "rw-------     16,777,216 " + time.Now().Add(-age).UTC().Format("2006/01/02 15:04:05") + " " + name
}

// base writes a base backup of that age into dir, and when start is given
// its marker as run_base does: start, the time the backup began, two
// hours before it ended, and the backup's time.
func base(t *testing.T, dir, date, start string, age time.Duration) {
	t.Helper()
	files := []string{filepath.Join(dir, "base-"+date+".tar.gz.age")}
	writeFile(t, files[0], "base")
	if start != "" {
		files = append(files, filepath.Join(dir, "base-"+date+".wal"))
		began := time.Now().Add(-age - 2*time.Hour).Unix()
		writeFile(t, files[1], start+" "+strconv.FormatInt(began, 10)+"\n")
	}
	at := time.Now().Add(-age)
	for _, f := range files {
		if err := os.Chtimes(f, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

const day = 24 * time.Hour

// pruned checks that the host recorded a prune for WALArchivePruneFailing
// and returns its time.
func pruned(t *testing.T, host string) string {
	t.Helper()
	record := readFile(t, filepath.Join(host, ".state", "metrics", "wal-prune.prom"))
	const metric = "\naiyori_wal_archive_prune_last_success_timestamp_seconds "
	_, at, found := strings.Cut(record, metric)
	if !found {
		t.Fatalf("wal-prune.prom:\n%s", record)
	}
	return strings.TrimSpace(at)
}

// The daily run prunes the WAL archive with the backups: the files of the
// segments before the first one of the oldest base backup kept go
// (segments, .partial ones, backup history), so do those of later names
// shipped before the earliest one began (another database's), even when
// younger than BACKUP_KEEP_DAYS. A base backup older than that counts no
// more; a timeline's history, the files of the segments a base backup
// kept needs, a directory and any file that is not a segment's, however
// old, stay.
func TestScheduledBackupPrunesTheWALArchive(t *testing.T) {
	t.Parallel()
	host, backups, bin, env := walHost(t,
		listed("d", ".", 0),
		listed("-", "000000010000000000000009.age", 20*day),
		listed("-", "00000001000000000000000F.age", 3*day),
		listed("-", "00000001000000000000000F.00000028.backup.age", 3*day),
		listed("-", "000000010000000000000010.age", 2*day+time.Hour),
		listed("-", "000000010000000000000011.age", 0),
		listed("-", "00000001000000000000000E.partial.age", day),
		listed("-", "000000010000000000000012.partial.age", 20*day),
		listed("-", "stray.age", 20*day),
		listed("-", "stray-new.age", day),
		listed("-", "0000000100000000000000A0.age", 30*day),
		listed("-", "000000010000000000000050.age", 3*day),
		listed("-", "00000002.history.age", 20*day),
		listed("d", "00000001000000000000000A.age", 20*day),
		listed("-", "notes.txt", 20*day),
	)
	base(t, backups, "2026-01-04", "000000010000000000000001", 9*day)
	base(t, backups, "2026-01-11", "000000010000000000000010", 2*day)
	base(t, backups, "2026-01-12", "000000010000000000000011", day)

	out, err := schedule(t, host, env, "run", "backup")
	if err != nil {
		t.Fatalf("run backup: %v\n%s", err, out)
	}
	assertFile(t, filepath.Join(bin, "deleted"),
		"/000000010000000000000009.age\n/00000001000000000000000F.age\n/00000001000000000000000F.00000028.backup.age\n"+
			"/00000001000000000000000E.partial.age\n/000000010000000000000012.partial.age\n/0000000100000000000000A0.age\n/000000010000000000000050.age\n")
	log := readFile(t, filepath.Join(bin, "rsync.log"))
	if !strings.Contains(log, "--list-only backup-host:aiyori-wal/\n") ||
		!strings.Contains(log, "--delete-missing-args ") || !strings.HasSuffix(log, "/empty/ backup-host:aiyori-wal/\n") {
		t.Errorf("rsync.log:\n%s", log)
	}
	absent(t, filepath.Join(backups, "base-2026-01-04.wal"))
	absent(t, filepath.Join(backups, "base-2026-01-04.tar.gz.age"))
	pruned(t, host)
}

// While a base backup kept has no marker (one taken before the schedule
// wrote them), the archive keeps what is not older than BACKUP_KEEP_DAYS,
// as the backups, and a timeline's history; so it does when no base
// backup is kept at all.
func TestScheduledBackupPrunesTheWALArchiveByAgeWithoutAMarker(t *testing.T) {
	t.Parallel()
	for name, unmarked := range map[string]bool{"unmarked": true, "none": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			host, backups, bin, env := walHost(t,
				listed("-", "000000010000000000000009.age", 9*day),
				listed("-", "000000010000000000000003.age", 6*day),
				listed("-", "00000001000000000000000F.partial.age", 9*day),
				listed("-", "00000002.history.age", 9*day),
			)
			if unmarked {
				base(t, backups, "2026-01-11", "000000010000000000000010", 2*day)
				base(t, backups, "2026-01-04", "", 5*day)
			}
			out, err := schedule(t, host, env, "run", "backup")
			if err != nil {
				t.Fatalf("run backup: %v\n%s", err, out)
			}
			assertFile(t, filepath.Join(bin, "deleted"), "/000000010000000000000009.age\n/00000001000000000000000F.partial.age\n")
		})
	}
}

// An archive that cannot be listed is not pruned, and the daily run
// fails, so the journal or syslog shows it, and WALArchivePruneFailing;
// the backup and its pruning are done.
func TestScheduledBackupFailsOnAWALArchiveItCannotList(t *testing.T) {
	t.Parallel()
	host, backups, bin, env := walHost(t)
	base(t, backups, "2026-01-04", "000000010000000000000001", 9*day)

	out, err := schedule(t, host, append(env, "RSYNC_FAIL=1"), "run", "backup")
	if err == nil || !strings.Contains(out, "could not list backup-host:aiyori-wal/") {
		t.Fatalf("run backup: %v\n%s", err, out)
	}
	absent(t, filepath.Join(bin, "deleted"))
	absent(t, filepath.Join(backups, "base-2026-01-04.tar.gz.age"))
	// A first prune that fails records its own time, so the alert fires
	// when prunes keep failing from the start.
	pruned(t, host)
	if _, err := os.Stat(filepath.Join(backups, time.Now().Format(time.DateOnly), "database.dump")); err != nil {
		t.Errorf("no backup of the day: %v", err)
	}
}

// A WAL_ARCHIVE_TO rsync would read as an option fails the daily run: the
// archive is not pruned, and the journal or syslog says so.
func TestScheduledBackupFailsOnAWALArchiveItCannotName(t *testing.T) {
	t.Parallel()
	host, backups, bin, env := walHost(t, listed("-", "000000010000000000000009.age", 9*day))
	writeFile(t, filepath.Join(host, ".env"), "BACKUP_ROOT="+backups+"\nWAL_ARCHIVE_TO=--rsh=x\nBACKUP_KEEP_DAYS=7\n")

	out, err := schedule(t, host, env, "run", "backup")
	if err == nil || !strings.Contains(out, "WAL_ARCHIVE_TO is '--rsh=x'") {
		t.Fatalf("run backup: %v\n%s", err, out)
	}
	absent(t, filepath.Join(bin, "deleted"))
}

// The weekly base backup notes the segment that was current before it
// began, beside it, once it is complete, and prunes the archive then
// too, for a host whose daily backup a hand-made line keeps.
func TestScheduledBaseBackupNotesItsFirstSegment(t *testing.T) {
	t.Parallel()
	host, backups, bin, env := walHost(t, listed("-", "000000010000000000000009.age", day))
	writeFile(t, filepath.Join(host, ".state", "backup-recipients.txt"), "age1test\n")
	writeScript(t, filepath.Join(bin, "age"), "cat\n")
	writeScript(t, filepath.Join(bin, "docker"), `case "$*" in
*"exec -T postgres psql -U postgres -Atc SELECT pg_walfile_name(pg_current_wal_lsn())") echo "${WAL_NOW-00000001000000000000002A}" ;;
*"exec -T postgres pg_basebackup "*) [ -z "${BASE_FAIL:-}" ] || exit 1; echo tar ;;
esac
`)

	out, err := schedule(t, host, env, "run", "base")
	if err != nil {
		t.Fatalf("run base: %v\n%s", err, out)
	}
	file := filepath.Join(backups, "base-"+time.Now().Format(time.DateOnly))
	marker := readFile(t, file+".wal")
	if !regexp.MustCompile(`^00000001000000000000002A [0-9]+\n$`).MatchString(marker) {
		t.Errorf("marker %q, want the segment and when the backup began", marker)
	}
	// The marker has the backup's time, so the daily run removes the two
	// together.
	backup, err := os.Stat(file + ".tar.gz.age")
	if err != nil {
		t.Fatalf("no base backup: %v", err)
	}
	noted, err := os.Stat(file + ".wal")
	if err != nil || !noted.ModTime().Equal(backup.ModTime()) {
		t.Errorf("marker time %v, backup time %v (%v)", noted.ModTime(), backup.ModTime(), err)
	}
	pruned(t, host)
	assertFile(t, filepath.Join(bin, "deleted"), "/000000010000000000000009.age\n")

	out, err = schedule(t, host, append(env, "WAL_NOW=../../etc"), "run", "base")
	if err == nil || !strings.Contains(out, "named '../../etc' as its current WAL segment") {
		t.Fatalf("run base with a bad answer: %v\n%s", err, out)
	}

	// A backup that fails leaves the marker of the one before it.
	out, err = schedule(t, host, append(env, "WAL_NOW=000000010000000000000030", "BASE_FAIL=1"), "run", "base")
	if err == nil {
		t.Fatalf("run base with a failing backup: %v\n%s", err, out)
	}
	assertFile(t, file+".wal", marker)
}

// shipping is a walHost whose PostgreSQL holds the archived segment files
// names, with an age that passes through.
func shipping(t *testing.T, names string) (string, string, []string) {
	t.Helper()
	host, _, bin, env := walHost(t)
	writeFile(t, filepath.Join(host, ".state", "backup-recipients.txt"), "age1test\n")
	writeScript(t, filepath.Join(bin, "age"), "cat\n")
	writeScript(t, filepath.Join(bin, "docker"), `case "$*" in
*"exec -T postgres find "*) [ -z "${FIND_FAIL:-}" ] || exit 1; printf '%s\n' `+names+` ;;
*"exec -T postgres cat "*) [ -z "${CAT_FAIL:-}" ] || exit 1; echo segment ;;
*"FROM pg_stat_archiver") echo "${ARCHIVING:-t}" ;;
esac
`)
	return host, bin, env
}

// The WAL shipping counts as done, for WALArchiveFailing, only when all of
// it worked: PostgreSQL answered and archives, and every segment was
// encrypted and moved. A run that fails keeps the time of the last one
// that did, fails, and removes no segment it did not ship.
func TestWALShippingRecordsOnlyWhatWorked(t *testing.T) {
	t.Parallel()
	const metric = "aiyori_wal_archive_last_success_timestamp_seconds "
	for name, c := range map[string]struct{ setting, want string }{
		"shipped":                    {"", ""},
		"PostgreSQL does not answer": {"FIND_FAIL=1", "could not list"},
		"a segment does not encrypt": {"CAT_FAIL=1", "could not encrypt"},
		"the destination is gone":    {"RSYNC_FAIL=1", "could not move"},
		"archive_command fails":      {"ARCHIVING=f", "does not archive its log"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			host, _, env := shipping(t, "/var/lib/postgresql/wal-archive/00000001000000000000002A")
			record := filepath.Join(host, ".state", "metrics", "wal-archive.prom")
			writeFile(t, record, metric+"1000\n")
			out, err := schedule(t, host, append(env, c.setting), "run", "wal")
			if (err == nil) != (c.want == "") || !strings.Contains(out, c.want) {
				t.Fatalf("run wal: %v, want %q\n%s", err, c.want, out)
			}
			if kept := strings.Contains(readFile(t, record), "\n"+metric+"1000\n"); kept != (c.want != "") {
				t.Errorf("kept the last success %v:\n%s", kept, readFile(t, record))
			}
			removed := strings.Contains(composeCalls(t, filepath.Join(host, "..", "..")), "postgres rm -f")
			if removed != (name != "PostgreSQL does not answer" && name != "a segment does not encrypt") {
				t.Errorf("removed the segment %v", removed)
			}
		})
	}
}

// Both counts of the WAL archive start with the schedule, so a shipping
// or a base backup that never runs is noticed too, and end with it.
func TestTheScheduleStartsAndEndsTheWALArchivesRecord(t *testing.T) {
	t.Parallel()
	host, _, env := shipping(t, "")
	writeFile(t, filepath.Join(host, ".state", "secrets", "postgres_password"), "x")
	files := []string{filepath.Join(host, ".state", "metrics", "wal-archive.prom"), filepath.Join(host, ".state", "metrics", "wal-base.prom")}
	out, err := schedule(t, host, env, "install")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	for _, file := range files {
		if !strings.Contains(readFile(t, file), "_last_success_timestamp_seconds ") {
			t.Errorf("%s:\n%s", file, readFile(t, file))
		}
	}
	writeFile(t, filepath.Join(host, ".env"), "BACKUP_ROOT="+physical(t, t.TempDir())+"\n")
	out, err = schedule(t, host, env, "install")
	if err != nil {
		t.Fatalf("install without the archive: %v\n%s", err, out)
	}
	for _, file := range files {
		absent(t, file)
	}
}
