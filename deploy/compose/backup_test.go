// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The containers backup.sh and the throwaway PostgreSQL of restore-test.sh
// start are as locked down as the stack's: no network, read-only, no
// capability, not root, and of an image the stack already runs and
// Dependabot updates.
func TestBackupContainersAreHardened(t *testing.T) {
	for _, script := range []string{"backup.sh", "throwaway-postgres.sh"} {
		raw, err := os.ReadFile(script)
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.ReplaceAll(string(raw), "\\\n", " ")
		runs := 0
		for line := range strings.Lines(joined) {
			if strings.Contains(line, "docker run ") {
				runs++
				checkHardenedRun(t, script, line)
			}
		}
		if runs == 0 {
			t.Errorf("%s starts no container", script)
		}
	}
}

// checkHardenedRun checks one docker run line of script.
func checkHardenedRun(t *testing.T, script, line string) {
	t.Helper()
	// A container whose stdout is the archive keeps no log of it: the
	// json-file log would copy it onto the disk again, several times larger.
	toFile := strings.Contains(strings.ReplaceAll(line, ">/dev/null", ""), ">")
	if toFile && !strings.Contains(line, "--log-driver none") {
		t.Errorf("%s: docker run that writes stdout to a file without --log-driver none", script)
	}
	for _, flag := range []string{"--read-only", "--cap-drop ALL", "--security-opt no-new-privileges", "--user "} {
		if !strings.Contains(line, flag) {
			t.Errorf("%s: docker run without %s", script, flag)
		}
	}
	if !strings.Contains(line, "--network none") {
		t.Errorf("%s: docker run with a network", script)
	}
	if !strings.Contains(line, `"$image"`) {
		t.Errorf("%s: docker run of an image the stack does not run", script)
	}
}

// The scripts take their images from compose.yaml's services through
// compose_image.
func TestBackupScriptsRunTheStacksImages(t *testing.T) {
	for script, images := range map[string][]string{
		"backup.sh":       {"compose_image postgres"},
		"restore-test.sh": {"compose_image postgres"},
	} {
		raw, err := os.ReadFile(script)
		if err != nil {
			t.Fatal(err)
		}
		for _, image := range images {
			if !strings.Contains(string(raw), image) {
				t.Errorf("%s: takes its image elsewhere than from compose.yaml (%s)", script, image)
			}
		}
		if strings.Contains(string(raw), "config --images") {
			t.Errorf("%s: config --images lists the dependencies' images too", script)
		}
	}
}

// init.sql creates pgvector's schema and extension before a restore, so
// the dump leaves them out; a restore of them would fail on the existing
// ones.
func TestTheBackupLeavesOutPgvectorsSchema(t *testing.T) {
	raw, err := os.ReadFile("backup.sh")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(raw)) {
		if strings.Contains(line, "pg_dump ") && !strings.HasPrefix(strings.TrimSpace(line), "#") && !strings.Contains(line, "--exclude-schema=pgvector") {
			t.Errorf("pg_dump without --exclude-schema=pgvector: %s", line)
		}
	}
	if !strings.Contains(string(raw), "--exclude-schema=pgvector") {
		t.Error("backup.sh dumps no database")
	}
}

// A backup leaves the host only encrypted: without the operator's age
// recipients backup.sh writes nothing, unless told to stay unencrypted.
func TestBackupRefusesWithoutRecipients(t *testing.T) {
	out := filepath.Join(t.TempDir(), "backup")
	cmd := exec.CommandContext(t.Context(), "./backup.sh", out)
	cmd.Env = append(os.Environ(), "AIYORI_STATE="+t.TempDir(), "BACKUP_RECIPIENTS=", "BACKUP_UNENCRYPTED=")
	b, err := cmd.CombinedOutput()
	if _, statErr := os.Stat(out); err == nil || statErr == nil || !strings.Contains(string(b), "no age recipients") {
		t.Errorf("backed up without recipients: %v\n%s", err, b)
	}
}

// ageShim writes into bin an age that seals by base64 behind a first line
// "age-test" and opens what it sealed, with any recipients and identity:
// the tests see what goes into age and what comes out, never plaintext on
// the disk.
func ageShim(t *testing.T, bin string) {
	t.Helper()
	writeScript(t, filepath.Join(bin, "age"), `case $1 in
--encrypt) echo age-test; base64 ;;
--decrypt) [ -r "$3" ] && [ "$(head -n 1 "$4")" = age-test ] && tail -n +2 "$4" | base64 -d ;;
*) exit 2 ;;
esac
`)
}

// sealed is content as ageShim seals it.
func sealed(content []byte) string {
	return "age-test\n" + base64.StdEncoding.EncodeToString(content) + "\n"
}

// opened is a file ageShim sealed, opened.
func opened(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	body, ok := strings.CutPrefix(string(b), "age-test\n")
	if !ok {
		t.Fatalf("%s is not sealed", path)
	}
	plain, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(body, "\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	return plain
}

// secretsArchive is a secrets.tar.gz of backup.sh holding files under
// secrets/.
func secretsArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "secrets/", Typeflag: tar.TypeDir, Mode: 0o700}); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := tw.WriteHeader(&tar.Header{Name: "secrets/" + name, Mode: 0o644, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// archived reads the files of a secrets.tar.gz.
func archived(t *testing.T, archive []byte) map[string]string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	files := map[string]string{}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return files
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			files[h.Name] = string(b)
		}
	}
}

// backupHost runs backup.sh against a state directory holding secrets,
// changed by prepare when not nil, with a dump that FAIL_DUMP fails (yes)
// or stops (a signal),
// with a docker that answers the dump and has no attachments volume, and
// returns the backup directory and what it printed.
func backupHost(t *testing.T, prepare func(state string), env ...string) (string, string, error) {
	t.Helper()
	return backupOf(t, ".", prepare, env...)
}

// backupOf is backupHost with the backup.sh of the deploy/compose given.
func backupOf(t *testing.T, compose string, prepare func(state string), env ...string) (string, string, error) {
	t.Helper()
	state := t.TempDir()
	writeFile(t, filepath.Join(state, "secrets", "secrets_kek"), "kek-0123456789abcdef")
	writeFile(t, filepath.Join(state, "secrets", "storage_encryption_key"), "storage-0123456789abcdef")
	if prepare != nil {
		prepare(state)
	}
	recipients := filepath.Join(state, "backup-recipients.txt")
	writeFile(t, recipients, "age1test\n")
	bin := t.TempDir()
	ageShim(t, bin)
	writeScript(t, filepath.Join(bin, "docker"), `case "$*" in
*pg_dump*) case "${FAIL_DUMP:-}" in '') echo dump ;; yes) exit 1 ;; *) kill -s "$FAIL_DUMP" 0 ;; esac ;;
*psql*) cat >/dev/null; echo "public.goose_migrations 7" ;;
"volume inspect"*) exit 1 ;;
esac
`)
	out := filepath.Join(t.TempDir(), "backup")
	cmd := exec.CommandContext(t.Context(), compose+"/backup.sh", out)
	cmd.Env = append(os.Environ(), append([]string{"PATH=" + bin + ":" + os.Getenv("PATH"),
		"AIYORI_STATE=" + state, "BACKUP_RECIPIENTS=" + recipients, "BACKUP_UNENCRYPTED="}, env...)...)
	// FAIL_DUMP names a signal for all the backup runs, not for the test.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	b, err := cmd.CombinedOutput()
	return out, string(b), err
}

// Each backup carries the host's secrets, encrypted like the rest and in
// its checksums; no file of it holds a secret in plaintext.
func TestBackupCarriesTheSecretsEncrypted(t *testing.T) {
	out, printed, err := backupHost(t, nil)
	if err != nil {
		t.Fatalf("backup: %v\n%s", err, printed)
	}
	got := archived(t, opened(t, filepath.Join(out, "secrets.tar.gz.age")))
	if got["secrets/secrets_kek"] != "kek-0123456789abcdef" || got["secrets/storage_encryption_key"] != "storage-0123456789abcdef" {
		t.Errorf("the secrets part holds %v", got)
	}
	sums, err := os.ReadFile(filepath.Join(out, "SHA256SUMS"))
	if err != nil || !strings.Contains(string(sums), " secrets.tar.gz.age\n") {
		t.Errorf("SHA256SUMS lists no secrets part: %q, %v", sums, err)
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(out, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte("0123456789abcdef")) {
			t.Errorf("%s holds a secret in plaintext", e.Name())
		}
	}
}

// A plaintext backup never writes the secrets: it leaves them out and says
// so.
func TestAPlaintextBackupLeavesTheSecretsOut(t *testing.T) {
	out, printed, err := backupHost(t, nil, "BACKUP_UNENCRYPTED=yes")
	if err != nil {
		t.Fatalf("backup: %v\n%s", err, printed)
	}
	matches, err := filepath.Glob(filepath.Join(out, "secrets*"))
	if err != nil || len(matches) != 0 || !strings.Contains(printed, "the secrets are left out") {
		t.Errorf("plaintext backup with secrets %v, %v:\n%s", matches, err, printed)
	}
}

// recorded reads the metrics backup.sh wrote into state for node-exporter.
func recorded(t *testing.T, state string) map[string]int64 {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(state, "metrics", "backup.prom"))
	if err != nil {
		t.Fatal(err)
	}
	metrics := map[string]int64{}
	for line := range strings.Lines(string(b)) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		name, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			t.Fatalf("backup.prom: %q", line)
		}
		metrics[name] = n
	}
	return metrics
}

// A complete backup records its time and the age BackupTooOld allows, in a
// file node-exporter, another user, may read, and leaves nothing else in
// the directory: the file appears whole by a rename, never half-written
// under the name node-exporter reads.
func TestABackupRecordsItsTime(t *testing.T) {
	var state string
	before := time.Now().Unix()
	_, printed, err := backupHost(t, func(s string) { state = s }, "BACKUP_MAX_AGE_HOURS=50")
	after := time.Now().Unix()
	if err != nil {
		t.Fatalf("backup: %v\n%s", err, printed)
	}
	got := recorded(t, state)
	if at := got["aiyori_backup_last_success_timestamp_seconds"]; at < before || at > after || got["aiyori_backup_max_age_seconds"] != 50*3600 {
		t.Errorf("recorded %v, want a time in [%d, %d] and 180000", got, before, after)
	}
	entries, err := os.ReadDir(filepath.Join(state, "metrics"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("the metrics directory holds %v, %v; want backup.prom alone", entries, err)
	}
	for path, want := range map[string]os.FileMode{"metrics": 0o755, "metrics/backup.prom": 0o644} {
		info, err := os.Stat(filepath.Join(state, path))
		if err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v, %v; want mode %v", path, info, err, want)
		}
	}
}

// Without BACKUP_MAX_AGE_HOURS the alert allows the daily cron's 24 hours
// and two more; a value that is no whole number of hours is refused before
// anything is written.
func TestTheBackupAgeLimit(t *testing.T) {
	var state string
	_, printed, err := backupHost(t, func(s string) { state = s }, "BACKUP_MAX_AGE_HOURS=")
	if err != nil {
		t.Fatalf("backup: %v\n%s", err, printed)
	}
	if got := recorded(t, state)["aiyori_backup_max_age_seconds"]; got != 26*3600 {
		t.Errorf("max age %d, want 26 hours", got)
	}
	for _, value := range []string{"0", "1.5", "-3", "08", "a day"} {
		out, printed, err := backupHost(t, nil, "BACKUP_MAX_AGE_HOURS="+value)
		if _, statErr := os.Stat(out); err == nil || statErr == nil || !strings.Contains(printed, "BACKUP_MAX_AGE_HOURS") {
			t.Errorf("BACKUP_MAX_AGE_HOURS=%s: %v, %v\n%s", value, err, statErr, printed)
		}
	}
}

// A failed backup leaves the last good one's time, so the alert still
// counts from it.
func TestAFailedBackupRecordsNothing(t *testing.T) {
	const last = "aiyori_backup_last_success_timestamp_seconds 1000\naiyori_backup_max_age_seconds 93600\n"
	var state string
	_, printed, err := backupHost(t, func(s string) {
		state = s
		writeFile(t, filepath.Join(s, "metrics", "backup.prom"), last)
	}, "FAIL_DUMP=yes")
	if err == nil {
		t.Fatalf("a failed dump passed:\n%s", printed)
	}
	assertFile(t, filepath.Join(state, "metrics", "backup.prom"), last)
}

// A complete backup whose time cannot be recorded is still a backup: it
// passes and says that the alert will fire.
func TestABackupThatCannotRecordItsTimeSaysSo(t *testing.T) {
	out, printed, err := backupHost(t, func(s string) { writeFile(t, filepath.Join(s, "metrics"), "not a directory") })
	if err != nil || !strings.Contains(printed, "BackupTooOld will fire") {
		t.Errorf("backup: %v\n%s", err, printed)
	}
	if _, err := os.Stat(filepath.Join(out, "SHA256SUMS")); err != nil {
		t.Errorf("no complete backup: %v", err)
	}
}

// secrets.sh, which every start runs before Compose, makes the directory
// node-exporter mounts, so it is the operator's and backup.sh may write
// into it; Docker would make a missing one as root.
func TestSecretsMakesTheMetricsDirectory(t *testing.T) {
	state := t.TempDir()
	out, err := runSecrets(t, state)
	if err != nil {
		t.Fatalf("secrets.sh: %v\n%s", err, out)
	}
	info, err := os.Stat(filepath.Join(state, "metrics"))
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o755 {
		t.Errorf("metrics: %v, %v; want a directory of mode 0755", info, err)
	}
	// The mark BackupNotScheduled reads; a second run keeps it whole.
	if out, err := runSecrets(t, state); err != nil {
		t.Fatalf("secrets.sh again: %v\n%s", err, out)
	}
	if host := readFile(t, filepath.Join(state, "metrics", "host.prom")); !strings.HasSuffix(host, "\naiyori_compose_host 1\n") {
		t.Errorf("host.prom:\n%s", host)
	}
}

// A metrics directory the operator cannot write, as Docker makes it,
// stops no start: secrets.sh leaves it and says to chown it.
func TestSecretsNamesAMetricsDirectoryItCannotWrite(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes any directory")
	}
	state := t.TempDir()
	metrics := filepath.Join(state, "metrics")
	if err := os.Mkdir(metrics, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(metrics, 0o755) })
	out, err := runSecrets(t, state)
	if err != nil || !strings.Contains(string(out), "chown it") {
		t.Errorf("secrets.sh: %v\n%s; want it to pass and name the directory", err, out)
	}
	info, err := os.Stat(metrics)
	if err != nil || info.Mode().Perm() != 0o555 {
		t.Errorf("metrics: %v, %v; want it left as it was", info, err)
	}
}

// restoreSecrets runs restore_secrets of compose.sh on a backup whose
// secrets.tar.gz.age is part (empty: none) and a state directory holding
// hostSecrets (none: no secrets directory), and returns the state
// directory and what it printed.
func restoreSecrets(t *testing.T, part string, hostSecrets map[string]string) (string, string, error) {
	t.Helper()
	backup := t.TempDir()
	if part != "" {
		writeFile(t, filepath.Join(backup, "secrets.tar.gz.age"), part)
	}
	state := t.TempDir()
	for name, content := range hostSecrets {
		writeFile(t, filepath.Join(state, "secrets", name), content)
	}
	if hostSecrets != nil {
		if err := os.MkdirAll(filepath.Join(state, "secrets"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	bin := t.TempDir()
	ageShim(t, bin)
	identity := filepath.Join(t.TempDir(), "identity")
	writeFile(t, identity, "AGE-SECRET-KEY-TEST")
	cmd := exec.CommandContext(t.Context(), "sh", "-c", `. ./compose.sh && restore_secrets "$0" "$1"`, backup, state)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "BACKUP_IDENTITY="+identity)
	b, err := cmd.CombinedOutput()
	return state, string(b), err
}

// secretsIn reads the files of a secrets directory.
func secretsIn(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[e.Name()] = string(b)
	}
	return files
}

// asides are the host's secrets restore_secrets moved aside.
func asides(t *testing.T, state string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(state, "secrets.*"))
	if err != nil {
		t.Fatal(err)
	}
	return matches
}

// A restore onto a host without secrets brings the backup's back.
func TestRestoreSecretsOntoAnEmptyHost(t *testing.T) {
	backup := map[string]string{"secrets_kek": "old", "storage_encryption_key": "files"}
	state, printed, err := restoreSecrets(t, sealed(secretsArchive(t, backup)), nil)
	if err != nil {
		t.Fatalf("restore: %v\n%s", err, printed)
	}
	if got := secretsIn(t, filepath.Join(state, "secrets")); !maps.Equal(got, backup) {
		t.Errorf("restored %v, want %v", got, backup)
	}
	if a := asides(t, state); len(a) != 0 {
		t.Errorf("left %v", a)
	}
}

// On the same host, secrets that hold the backup's unchanged stay, with
// what a newer release added and a Redis ACL secrets.sh writes anew.
func TestRestoreSecretsKeepsTheHostsWhenTheyHoldTheBackups(t *testing.T) {
	host := map[string]string{"secrets_kek": "old", "audit_target_key": "added later", "redis_users_acl": "newer rules"}
	state, printed, err := restoreSecrets(t, sealed(secretsArchive(t, map[string]string{"secrets_kek": "old", "redis_users_acl": "older rules"})), host)
	if err != nil {
		t.Fatalf("restore: %v\n%s", err, printed)
	}
	if got := secretsIn(t, filepath.Join(state, "secrets")); !maps.Equal(got, host) {
		t.Errorf("the host's secrets became %v, want %v", got, host)
	}
	if a := asides(t, state); len(a) != 0 {
		t.Errorf("left %v", a)
	}
}

// After a rotation since the backup the host's secrets differ: the
// backup's, which opened its data, replace them, and the host's are kept
// aside, never deleted.
func TestRestoreSecretsReplacesRotatedOnesAndKeepsThemAside(t *testing.T) {
	backup := map[string]string{"secrets_kek": "old", "secrets_keks_older": ""}
	host := map[string]string{"secrets_kek": "new", "secrets_keks_older": "old\n"}
	state, printed, err := restoreSecrets(t, sealed(secretsArchive(t, backup)), host)
	if err != nil {
		t.Fatalf("restore: %v\n%s", err, printed)
	}
	if got := secretsIn(t, filepath.Join(state, "secrets")); !maps.Equal(got, backup) {
		t.Errorf("restored %v, want %v", got, backup)
	}
	a := asides(t, state)
	if len(a) != 1 || !strings.Contains(a[0], "secrets.replaced-") || !strings.Contains(printed, a[0]) {
		t.Fatalf("kept the host's secrets in %v:\n%s", a, printed)
	}
	if got := secretsIn(t, a[0]); !maps.Equal(got, host) {
		t.Errorf("kept %v aside, want %v", got, host)
	}
}

// A backup without secrets leaves the host's, and fails on a host without
// any; one whose secrets do not decrypt changes nothing.
func TestRestoreSecretsWithoutThem(t *testing.T) {
	if _, printed, err := restoreSecrets(t, "", nil); err == nil || !strings.Contains(printed, "put back the copy kept apart") {
		t.Errorf("restored without any secrets: %v\n%s", err, printed)
	}
	host := map[string]string{"secrets_kek": "new"}
	state, printed, err := restoreSecrets(t, "", host)
	if err != nil || !maps.Equal(secretsIn(t, filepath.Join(state, "secrets")), host) {
		t.Errorf("changed the host's secrets: %v\n%s", err, printed)
	}
}

// A secrets part that does not decrypt changes nothing.
func TestRestoreSecretsThatDoNotDecrypt(t *testing.T) {
	host := map[string]string{"secrets_kek": "new"}
	state, printed, err := restoreSecrets(t, "not sealed\n", host)
	if err == nil || !strings.Contains(printed, "do not decrypt") {
		t.Errorf("restored a part that does not decrypt: %v\n%s", err, printed)
	}
	if got := secretsIn(t, filepath.Join(state, "secrets")); !maps.Equal(got, host) {
		t.Errorf("the host's secrets became %v", got)
	}
	if a := asides(t, state); len(a) != 0 {
		t.Errorf("left %v", a)
	}
}

// A backup refuses secrets that are more than regular files, which a
// restore would refuse.
func TestBackupRefusesALinkAmongTheSecrets(t *testing.T) {
	out, printed, err := backupHost(t, func(state string) {
		if err := os.Symlink("/etc/hosts", filepath.Join(state, "secrets", "vapid_private_key")); err != nil {
			t.Fatal(err)
		}
	})
	if _, statErr := os.Stat(out); err == nil || statErr == nil || !strings.Contains(printed, "more than regular files") {
		t.Errorf("backed up a link among the secrets: %v\n%s", err, printed)
	}
}

// craftedArchive is a secrets.tar.gz as someone who may write the backup
// store could seal it: entries with any type, a link's target in
// Linkname.
func craftedArchive(t *testing.T, entries ...*tar.Header) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, h := range entries {
		if h.Typeflag == tar.TypeReg {
			h.Size = int64(len("crafted"))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte("crafted")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A part with a link, as the secrets directory or among them, or with
// anything else than regular files in secrets/, is refused: the host's
// secrets stay, nothing is moved aside or left behind, and the link's
// target is untouched.
func TestRestoreSecretsRefusesACraftedPart(t *testing.T) {
	outside := t.TempDir()
	target := filepath.Join(outside, "target")
	writeFile(t, target, "outside")
	dir := &tar.Header{Name: "secrets/", Typeflag: tar.TypeDir, Mode: 0o700}
	file := &tar.Header{Name: "secrets/secrets_kek", Typeflag: tar.TypeReg, Mode: 0o644}
	for name, part := range map[string][]*tar.Header{
		"a link among them":  {dir, file, {Name: "secrets/storage_encryption_key", Typeflag: tar.TypeSymlink, Linkname: target}},
		"a linked directory": {{Name: "secrets", Typeflag: tar.TypeSymlink, Linkname: outside}},
		"a hard link":        {dir, file, {Name: "secrets/audit_chain_key", Typeflag: tar.TypeLink, Linkname: "secrets/secrets_kek"}},
		"a nested directory": {dir, file, {Name: "secrets/sub/", Typeflag: tar.TypeDir, Mode: 0o700}},
		"a named pipe":       {dir, file, {Name: "secrets/x", Typeflag: tar.TypeFifo, Mode: 0o644}},
	} {
		t.Run(name, func(t *testing.T) {
			host := map[string]string{"secrets_kek": "new"}
			state, printed, err := restoreSecrets(t, sealed(craftedArchive(t, part...)), host)
			if err == nil {
				t.Fatalf("restored a crafted part:\n%s", printed)
			}
			info, lerr := os.Lstat(filepath.Join(state, "secrets"))
			if lerr != nil || !info.IsDir() {
				t.Fatalf("the host's secrets are no directory: %v, %v", info, lerr)
			}
			if got := secretsIn(t, filepath.Join(state, "secrets")); !maps.Equal(got, host) {
				t.Errorf("the host's secrets became %v", got)
			}
			if a := asides(t, state); len(a) != 0 {
				t.Errorf("left %v", a)
			}
			assertFile(t, target, "outside")
		})
	}
	// Onto a host without secrets, a linked directory installs nothing.
	state, printed, err := restoreSecrets(t, sealed(craftedArchive(t, &tar.Header{Name: "secrets", Typeflag: tar.TypeSymlink, Linkname: outside})), nil)
	if _, lerr := os.Lstat(filepath.Join(state, "secrets")); err == nil || lerr == nil {
		t.Errorf("installed a crafted part on an empty host: %v\n%s", err, printed)
	}
}

// A backup carries what belongs to its database and is no secret: the
// release, the head of the audit chain and the schedule's settings.
func TestBackupCarriesTheReleaseTheAuditHeadAndTheSchedule(t *testing.T) {
	compose := t.TempDir()
	for _, script := range []string{"backup.sh", "compose.sh"} {
		writeScript(t, filepath.Join(compose, script), readFile(t, script))
	}
	writeFile(t, filepath.Join(compose, ".env"), "BACKUP_COPY_TO=backup-host:aiyori/\nBACKUP_KEEP_DAYS=30\nBACKUP_ROOT=/srv/backups\n")
	out, printed, err := backupOf(t, compose, func(state string) {
		writeFile(t, filepath.Join(state, "release"), "v1.0.0\n")
		writeFile(t, filepath.Join(state, "audit-head"), "12:key:ab01:1\n")
	})
	if err != nil {
		t.Fatalf("backup: %v\n%s", err, printed)
	}
	assertFile(t, filepath.Join(out, "release"), "v1.0.0\n")
	assertFile(t, filepath.Join(out, "audit-head"), "12:key:ab01:1\n")
	assertFile(t, filepath.Join(out, "schedule.env"), "BACKUP_KEEP_DAYS=30\nBACKUP_COPY_TO=backup-host:aiyori/\n")
	sums := readFile(t, filepath.Join(out, "SHA256SUMS"))
	for _, name := range []string{"release", "audit-head", "schedule.env"} {
		if !strings.Contains(sums, "  "+name+"\n") && !strings.Contains(sums, "  ./"+name+"\n") {
			t.Errorf("SHA256SUMS leaves out %s:\n%s", name, sums)
		}
	}
}

// A backup that fails or that a signal stops leaves nothing where a
// complete one would lie, so the next one of the day can take its place.
func TestAStoppedBackupLeavesNothingBehind(t *testing.T) {
	for _, how := range []string{"yes", "HUP", "INT", "TERM"} {
		t.Run(how, func(t *testing.T) {
			out, printed, err := backupHost(t, nil, "FAIL_DUMP="+how)
			if err == nil {
				t.Fatalf("a stopped backup passed:\n%s", printed)
			}
			absent(t, out)
		})
	}
}
