// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"cmp"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// The upgrade.env of a v1.0.0 that stops the roles of a host on v0.9.3, and
// of one that keeps them running.
const (
	stopping = "FROM=v0.9.0\nSTOP=v1.0.0\n"
	running  = "FROM=v0.9.0\nSTOP=\n"
)

// upgrade is a release tag (v1.0.0 when empty) whose bundle holds a
// deploy/ named NEW with upgradeEnv as its upgrade.env, deployed on a host
// named OLD that runs running (none when empty). It returns the host's
// root, the backup and what the release printed, and fails the test when
// the release's success is not wantOK. smokeFails makes the new release's
// smoke test fail once.
type upgrade struct {
	tag, running, upgradeEnv string
	smokeFails, wantOK       bool
	// imageVersion is the version label of the running api's image;
	// backupFails makes the backup fail.
	imageVersion string
	backupFails  bool
	// image replaces the running api's image in .env.
	image string
	// noIdentity leaves out BACKUP_IDENTITY, the backup's age identity;
	// sealed makes the backup encrypted, which that identity cannot open.
	noIdentity, sealed bool
	// previousWaitsNot gives the release before a smoke test that does not
	// wait for a trusted certificate (v0.4.1 and older), and the host
	// presents an untrusted one once more right after the release failed,
	// as Traefik does while the stack restarts.
	previousWaitsNot bool
	// settings are more of the host's environment.
	settings []string
	// backups is BACKUP_ROOT in .env; set, the backup goes where release
	// puts it by default, BACKUP_ROOT/<date>-before-<tag>, not to BACKUP_DIR.
	backups string
	// images, set, are the images Docker holds (imageStore).
	images string
	// knowsNoAnonymousPolls makes the release before one whose deploy.sh
	// names no close-anonymous-polls, as those before anonymous polls.
	knowsNoAnonymousPolls bool
}

func (u upgrade) run(t *testing.T) (root, backup, out string) {
	t.Helper()
	h := u.host(t)
	out, err := h.deploy(t, nil, "release", u.release())
	if (err == nil) != u.wantOK {
		t.Fatalf("release: %v, want success %v:\n%s", err, u.wantOK, out)
	}
	backup = h.backup
	if u.backups != "" {
		backup = takenBackup(u.backups, u.release())
	}
	return h.root, backup, out
}

// upgradeHost is the host of an upgrade before its release: its root, its
// deploy/compose, its tools, the backup's directory without BACKUP_ROOT,
// and the environment deploy.sh runs in.
type upgradeHost struct {
	root, compose, bin, backup string
	env                        []string
}

// deploy runs the host's deploy.sh as a terminal does, in a process group
// of its own, with more settings.
func (h upgradeHost) deploy(t *testing.T, settings []string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), filepath.Join(h.compose, "deploy.sh"), args...)
	cmd.Env = append(slices.Clone(h.env), settings...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// asBefore checks that the release before runs on the host again and
// verified its audit chain last.
func (h upgradeHost) asBefore(t *testing.T) {
	t.Helper()
	assertFile(t, filepath.Join(h.root, "deploy", "OLD"), "OLD")
	assertFile(t, filepath.Join(h.compose, ".state", "release"), "v0.9.3\n")
	assertFile(t, filepath.Join(h.compose, ".state", "audit-head"), "7:OLD:ab01:1\n")
	if env := readFile(t, filepath.Join(h.compose, ".env")); !strings.HasSuffix(env, "\n"+imagesEnv("old")) {
		t.Errorf(".env does not name the images before:\n%s", env)
	}
	if calls := composeCalls(t, h.root); !strings.Contains(calls[strings.LastIndex(calls, "promtool")+1:], "audit-verify -anchor ") {
		t.Errorf("did not end with the audit chain:\n%s", calls)
	}
}

func (u upgrade) host(t *testing.T) upgradeHost {
	t.Helper()
	origin, sha := originRepo(t)
	root, host := newHost(t, "OLD")
	u.before(t, host)
	src := t.TempDir()
	hostTree(t, filepath.Join(src, "deploy", "compose"), "NEW")
	writeFile(t, filepath.Join(src, "deploy", "upgrade.env"), u.upgradeEnv)
	writeFile(t, filepath.Join(src, "deploy", "bundle-version"), u.release()+"\n")
	bundle := filepath.Join(t.TempDir(), "bundle.tar.gz")
	run(t, src, "tar", "-czf", bundle, "deploy")
	data, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	tag := u.release()
	files := releaseFiles(tag, imagesEnv("new"), certificate(tag, sha["a"]))
	files["deploy-"+tag+".tar.gz"] = string(data)
	backup := filepath.Join(root, "backup")
	bin := releaseShims(t, origin, map[string]map[string]string{tag: files})
	if u.images != "" {
		imageStore(t, bin, u.images, "")
	}
	env := hostEnv(bin)
	if u.backups == "" {
		env = append(env, "BACKUP_DIR="+backup)
	}
	return upgradeHost{root: root, compose: host, bin: bin, backup: backup, env: append(env, u.env(t)...)}
}

// release is the tag the upgrade deploys.
func (u upgrade) release() string { return cmp.Or(u.tag, "v1.0.0") }

// before is the host as the release before left it: its .env, its
// record of the release and the audit head, and a schedule.sh that knows
// no prune, as those of 0.4.5 and before.
func (u upgrade) before(t *testing.T, host string) {
	t.Helper()
	writeFile(t, filepath.Join(host, ".env"), u.dotenv())
	if u.previousWaitsNot {
		leaveOut(t, filepath.Join(host, "deploy.sh"), "\ttrusted \"$smoke_url\" \"${smoke_get[@]}\"\n")
	}
	leaveOut(t, filepath.Join(host, "schedule.sh"), "\"prune \"*) prune_releases \"${2:-}\" ;;\n")
	if u.knowsNoAnonymousPolls {
		script := filepath.Join(host, "deploy.sh")
		b, err := os.ReadFile(script)
		if err != nil {
			t.Fatal(err)
		}
		writeScript(t, script, strings.TrimPrefix(strings.ReplaceAll(string(b), "close-anonymous-polls", "close-nothing"), "#!/bin/sh\n"))
	}
	if u.running != "" {
		writeFile(t, filepath.Join(host, ".state", "release"), u.running+"\n")
	}
	writeFile(t, filepath.Join(host, ".state", "audit-head"), "7:before:ab01:1\n")
}

// leaveOut takes line out of the script, which must hold it.
func leaveOut(t *testing.T, script, line string) {
	t.Helper()
	b, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), line) {
		t.Fatalf("%s has no line %q to leave out", script, line)
	}
	writeScript(t, script, strings.Replace(string(b), line, "", 1))
}

// takenBackup is the one backup a release took into backups, by the
// date deploy.sh gave it; empty unless there is exactly one.
func takenBackup(backups, tag string) string {
	found, err := filepath.Glob(filepath.Join(backups, "*-before-"+tag))
	if err != nil || len(found) != 1 {
		return ""
	}
	return found[0]
}

// dotenv is the host's .env before the release.
func (u upgrade) dotenv() string {
	dotenv := "PUBLIC_HOST=chat.example.org\n" + imagesEnv("old")
	if u.image != "" {
		dotenv += "AIYORI_IMAGE=" + u.image + "\n"
	}
	if u.previousWaitsNot {
		// Only a public certificate is waited for.
		dotenv += "PUBLIC_TLS=ops@example.org\n"
	}
	if u.backups != "" {
		dotenv += "BACKUP_ROOT=" + u.backups + "\n"
	}
	return dotenv
}

// env is what the upgrade's settings add to the host's environment.
func (u upgrade) env(t *testing.T) []string {
	t.Helper()
	env := append([]string{"IMAGE_VERSION=" + u.imageVersion}, u.settings...)
	if !u.noIdentity {
		identity := filepath.Join(t.TempDir(), "identity")
		writeFile(t, identity, "AGE-SECRET-KEY-TEST")
		env = append(env, "BACKUP_IDENTITY="+identity)
	}
	if u.sealed {
		env = append(env, "BACKUP_SEALED=1")
	}
	if u.backupFails {
		env = append(env, "BACKUP_FAILS=1")
	}
	if u.smokeFails {
		fail := filepath.Join(t.TempDir(), "smoke-fails")
		writeFile(t, fail, "")
		env = append(env, "SMOKE_FAILS="+fail)
		if u.previousWaitsNot {
			tls := filepath.Join(t.TempDir(), "tls-fails")
			writeFile(t, tls, "0")
			env = append(env, "TLS_FAILS="+tls, "TLS_FAILS_AFTER=1")
		}
	}
	return env
}

// A host that runs a release is marked as one whose backups are its own to
// schedule, which BackupNotScheduled reads, also where the schedule could
// not be installed. A stack that never ran one, as for development, is not.
func TestDeployMarksAHostThatRunsARelease(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		running string
		marked  bool
	}{"runs a release": {"v0.9.3", true}, "for development": {"", false}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := upgrade{running: c.running, upgradeEnv: running}.host(t)
			writeScript(t, filepath.Join(h.compose, "schedule.sh"), "exit 1\n")
			out, err := h.deploy(t, nil, "start")
			if err != nil {
				t.Fatalf("start: %v\n%s", err, out)
			}
			mark := filepath.Join(h.compose, ".state", "metrics", "host.prom")
			if !c.marked {
				absent(t, mark)
			} else if got := readFile(t, mark); !strings.HasSuffix(got, "\naiyori_compose_host 1\n") {
				t.Errorf("host.prom:\n%s", got)
			}
		})
	}
}

// auditCalls are the audit-verify runs among the compose calls.
func auditCalls(t *testing.T, root string) string {
	t.Helper()
	var calls []string
	for call := range strings.Lines(composeCalls(t, root)) {
		if strings.Contains(call, "api audit-verify") {
			calls = append(calls, call)
		}
	}
	return strings.Join(calls, "")
}

// composeCalls is what Compose was asked since the host was made.
func composeCalls(t *testing.T, root string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "compose-calls"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// A release whose upgrade.env names it as STOP stops the api and the work
// role of an older host before the backup, verifies the audit chain
// against the kept head and records the release and the new head.
func TestDeployStopsBeforeTheBackupWhenTheReleaseAsks(t *testing.T) {
	t.Parallel()
	root, backup, out := upgrade{running: "v0.9.3", upgradeEnv: "# a comment\nFROM=v0.9.0\nSTOP=v1.0.0\n", wantOK: true}.run(t)
	calls := composeCalls(t, root)
	if !strings.HasPrefix(calls, "stop api work\n") {
		t.Errorf("did not stop api and work first:\n%s", calls)
	}
	if !strings.Contains(calls, "run --rm --no-deps -T api audit-verify -anchor 7:before:ab01:1\n") {
		t.Errorf("did not verify the chain against the kept head:\n%s", calls)
	}
	if _, err := os.Stat(filepath.Join(backup, "stopped")); err != nil {
		t.Errorf("the backup is not marked stopped: %v\n%s", err, out)
	}
	host := filepath.Join(root, "deploy", "compose")
	assertFile(t, filepath.Join(host, ".state", "release"), "v1.0.0\n")
	assertFile(t, filepath.Join(host, ".state", "audit-head"), "7:NEW:ab01:1\n")
}

// A host that runs STOP or a later release, or a release that names no
// STOP, keeps the api and the work role running during the migrations.
func TestDeployKeepsTheRolesRunningWithoutAStop(t *testing.T) {
	t.Parallel()
	for name, u := range map[string]upgrade{
		"at STOP":        {running: "v1.0.0", upgradeEnv: "FROM=v0.9.0\nSTOP=v1.0.0\n", wantOK: true},
		"after STOP":     {running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=v0.9.1\n", wantOK: true},
		"no STOP":        {upgradeEnv: "FROM=v0.9.0\nSTOP=\n", wantOK: true},
		"no upgrade.env": {running: "v0.9.3", wantOK: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root, backup, _ := u.run(t)
			if calls := composeCalls(t, root); strings.Contains(calls, "stop api work") {
				t.Errorf("stopped the roles:\n%s", calls)
			}
			if _, err := os.Stat(filepath.Join(backup, "stopped")); err == nil {
				t.Error("the backup is marked stopped")
			}
		})
	}
}

// A host older than FROM, or an upgrade.env that holds anything but its
// two settings, is refused before the host changes.
func TestDeployRefusesAnUpgradeItCannotMake(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		u    upgrade
		want string
	}{
		"older than FROM":   {upgrade{running: "v0.8.9", upgradeEnv: "FROM=v0.9.0\nSTOP=\n"}, "v0.8.9 is older than v0.9.0"},
		"a crafted setting": {upgrade{running: "v0.9.3", upgradeEnv: "FROM=$(touch /tmp/x)\n"}, "upgrade.env: refused"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root, backup, out := c.u.run(t)
			if !strings.Contains(out, c.want) {
				t.Errorf("want %q:\n%s", c.want, out)
			}
			if calls := composeCalls(t, root); calls != "" {
				t.Errorf("ran Compose:\n%s", calls)
			}
			if _, err := os.Stat(backup); err == nil {
				t.Error("took a backup")
			}
		})
	}
}

// A release that fails after its backup rolls back by itself: the deploy/
// and images that ran before, and, after a stop, the backup's database,
// which the release before needs.
func TestDeployRollsBackWhenAReleaseFails(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		u       upgrade
		restore bool
	}{
		"without a stop": {upgrade{running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=\n", smokeFails: true}, false},
		"after a stop":   {upgrade{running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=v1.0.0\n", smokeFails: true}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root, _, out := c.u.run(t)
			if !strings.Contains(out, "rolled back; the release before runs again") {
				t.Fatalf("did not roll back:\n%s", out)
			}
			calls := composeCalls(t, root)
			if restored := strings.Contains(calls, "pg_restore -U postgres -d aiyori --exit-on-error --single-transaction\n"); restored != c.restore {
				t.Errorf("restored the database %v, want %v:\n%s", restored, c.restore, calls)
			}
			host := filepath.Join(root, "deploy", "compose")
			assertFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org\n"+imagesEnv("old"))
			assertFile(t, filepath.Join(root, "deploy", "OLD"), "OLD")
			assertFile(t, filepath.Join(host, ".state", "release"), "v0.9.3\n")
			// The chain of the release put back is verified against the
			// head it was backed up with.
			if !strings.HasSuffix(strings.TrimSpace(auditCalls(t, root)), "-anchor 7:before:ab01:1") {
				t.Errorf("did not end with the audit chain:\n%s", calls)
			}
			assertFile(t, filepath.Join(host, ".state", "audit-head"), "7:OLD:ab01:1\n")
		})
	}
}

// A rollback to a release that knows no anonymous poll (docs/explanation/documents-and-polls.md) closes
// every open one first, with the failed release's image, since the
// release before would store each vote with its voter; a closing that
// fails or times out never stops the rollback, and its container goes.
// A release before that knows them keeps them open.
func TestDeployRollbackClosesAnonymousPollsFirst(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		u     upgrade
		close bool
	}{
		"the release before knows none": {upgrade{knowsNoAnonymousPolls: true}, true},
		"the closing fails":             {upgrade{knowsNoAnonymousPolls: true, settings: []string{"CLOSE_FAILS=1"}}, true},
		"the release before knows them": {upgrade{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dockerLog := filepath.Join(t.TempDir(), "docker.log")
			c.u.settings = append(slices.Clone(c.u.settings), "DOCKER_LOG="+dockerLog)
			c.u.running, c.u.upgradeEnv, c.u.smokeFails = "v0.9.3", "FROM=v0.9.0\nSTOP=\n", true
			root, _, out := c.u.run(t)
			if !strings.Contains(out, "rolled back; the release before runs again") {
				t.Fatalf("did not roll back:\n%s", out)
			}
			calls := strings.Split(composeCalls(t, root), "\n")
			at := slices.IndexFunc(calls, closing)
			if (at >= 0) != c.close {
				t.Fatalf("closed the anonymous polls %v, want %v:\n%s", at >= 0, c.close, strings.Join(calls, "\n"))
			}
			if c.close {
				closedFirst(t, root, calls, at)
				removedOnFailure(t, calls[at], dockerLog, slices.Contains(c.u.settings, "CLOSE_FAILS=1"))
			}
		})
	}
}

// closing is the compose call that closes the anonymous polls: in a
// container of its own name, for at most 10 minutes.
func closing(call string) bool {
	return strings.HasPrefix(call, "timeout 10m run --name aiyori-close-anonymous-polls-") &&
		strings.HasSuffix(call, " --rm --no-deps -T api close-anonymous-polls")
}

// removedOnFailure checks that a closing that failed, as a timeout does,
// had its container removed by name, and one that did not, not.
func removedOnFailure(t *testing.T, call, dockerLog string, failed bool) {
	t.Helper()
	name := strings.Fields(call)[4]
	logged, err := os.ReadFile(dockerLog)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if removed := strings.Contains(string(logged), "rm -f "+name+"\n"); removed != failed {
		t.Errorf("removed %s %v, want %v; docker calls:\n%s", name, removed, failed, logged)
	}
}

// closedFirst checks that the closing, the compose call at, ran with the
// newer release after it stopped the api and the work role, so no poll
// is made or voted on after the closing read them, and before the
// release before started.
func closedFirst(t *testing.T, root string, calls []string, at int) {
	t.Helper()
	if at == 0 || calls[at-1] != "stop api work" {
		t.Errorf("closed them without stopping the api and the work role first:\n%s", strings.Join(calls, "\n"))
	}
	by, err := os.ReadFile(filepath.Join(root, "composed-by"))
	if err != nil {
		t.Fatal(err)
	}
	byLine := strings.Split(string(by), "\n")
	if byLine[at] != "NEW" || slices.Contains(byLine[:at], "OLD") {
		t.Errorf("closed them by %s after the release before started (%v)", byLine[at], byLine)
	}
}

// A rollback waits for a trusted certificate itself before the release
// before smoke-tests, so behind Traefik it succeeds even when that
// release's smoke test does not wait.
func TestDeployRollbackWaitsForATrustedCertificate(t *testing.T) {
	t.Parallel()
	root, _, out := upgrade{running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=\n", smokeFails: true, previousWaitsNot: true}.run(t)
	if !strings.Contains(out, "rolled back; the release before runs again") {
		t.Fatalf("did not roll back:\n%s", out)
	}
	assertFile(t, filepath.Join(root, "deploy", "compose", ".state", "release"), "v0.9.3\n")
}

// A host deployed before the release was recorded (0.2.0 and older) runs
// the release its api's image names: Aiyori's host on v0.2.0 upgrades to
// a release with STOP=v0.2.0 without a stop.
func TestDeployReadsTheReleaseOfAnUnrecordedHostFromItsImage(t *testing.T) {
	t.Parallel()
	for name, u := range map[string]upgrade{
		"by its label": {imageVersion: "v1.0.0"},
		"by its tag":   {image: "ghcr.io/data-insights-ai/aiyori:v1.0.0"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			u.upgradeEnv, u.wantOK = "FROM=v0.9.0\nSTOP=v1.0.0\n", true
			root, _, _ := u.run(t)
			if calls := composeCalls(t, root); strings.Contains(calls, "stop api work") {
				t.Errorf("stopped a host that runs v1.0.0:\n%s", calls)
			}
		})
	}
}

// A backup that fails after the stop leaves the host as it was: the api
// and the work role start again.
func TestDeployStartsTheRolesAgainWhenTheBackupFails(t *testing.T) {
	t.Parallel()
	root, _, out := upgrade{running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=v1.0.0\n", backupFails: true}.run(t)
	calls := composeCalls(t, root)
	if !strings.HasPrefix(calls, "stop api work\nstart api work\n") || !strings.Contains(out, "run again, nothing changed") {
		t.Errorf("did not start the roles again:\n%s\n%s", calls, out)
	}
}

// A release that stops the one before restores the backup's database on
// a failure, so without the identity that decrypts it nothing stops.
func TestDeployRefusesAStopWithoutTheBackupIdentity(t *testing.T) {
	t.Parallel()
	root, _, out := upgrade{running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=v1.0.0\n", noIdentity: true}.run(t)
	if calls := composeCalls(t, root); calls != "" || !strings.Contains(out, "BACKUP_IDENTITY") {
		t.Errorf("went on without the identity:\n%s\n%s", calls, out)
	}
}

// A stop's way back restores the backup's database, so a backup the
// identity cannot decrypt stops the release before anything changed: the
// database is never dropped and the roles start again.
func TestDeployStopsWhenTheBackupDoesNotDecrypt(t *testing.T) {
	t.Parallel()
	root, _, out := upgrade{running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=v1.0.0\n", sealed: true}.run(t)
	calls := composeCalls(t, root)
	if strings.Contains(calls, "DROP DATABASE") || !strings.Contains(calls, "start api work") || !strings.Contains(out, "does not decrypt") {
		t.Errorf("went on with a backup it cannot restore:\n%s\n%s", calls, out)
	}
}

// A rollback that restores the backup's database restores its secrets
// where the host's differ, as after a rotation, keeping the host's aside,
// and then takes the stack down so every container starts on them; with
// the host's holding the backup's, nothing of them changes.
func TestDeployRollbackRestoresTheBackupsSecrets(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		hostKEK string
		down    bool
	}{
		"after a rotation": {"new", true},
		"unchanged":        {"old", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root, host := newHost(t, "NEW")
			writeFile(t, filepath.Join(host, ".env"), "PUBLIC_HOST=chat.example.org\n"+imagesEnv("new"))
			writeFile(t, filepath.Join(host, ".state", "secrets", "secrets_kek"), c.hostKEK)
			src := t.TempDir()
			hostTree(t, filepath.Join(src, "deploy", "compose"), "OLD")
			backup := filepath.Join(root, "backup")
			if err := os.MkdirAll(backup, 0o700); err != nil {
				t.Fatal(err)
			}
			run(t, src, "tar", "-czf", filepath.Join(backup, "deploy.previous.tar.gz"), "deploy")
			writeFile(t, filepath.Join(backup, "images.env.previous"), imagesEnv("old"))
			writeFile(t, filepath.Join(backup, "stopped"), "")
			writeFile(t, filepath.Join(backup, "database.dump"), testDump)
			writeFile(t, filepath.Join(backup, "secrets.tar.gz.age"), sealed(secretsArchive(t, map[string]string{"secrets_kek": "old"})))
			writeFile(t, filepath.Join(backup, "SHA256SUMS"), "")
			bin := releaseShims(t, t.TempDir(), nil)
			ageShim(t, bin)
			identity := filepath.Join(t.TempDir(), "identity")
			writeFile(t, identity, "AGE-SECRET-KEY-TEST")

			cmd := exec.CommandContext(t.Context(), filepath.Join(host, "deploy.sh"), "rollback", backup)
			cmd.Env = append(hostEnv(bin), "BACKUP_IDENTITY="+identity)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("rollback: %v\n%s", err, out)
			}
			assertFile(t, filepath.Join(host, ".state", "secrets", "secrets_kek"), "old")
			calls := composeCalls(t, root)
			if down := strings.Contains(calls, "\ndown\n"); down != c.down {
				t.Errorf("took the stack down %v, want %v:\n%s", down, c.down, calls)
			}
			aside, err := filepath.Glob(filepath.Join(host, ".state", "secrets.replaced-*"))
			if err != nil || (len(aside) == 1) != c.down {
				t.Fatalf("kept the host's secrets aside in %v, %v:\n%s", aside, err, out)
			}
			if c.down {
				assertFile(t, filepath.Join(aside[0], "secrets_kek"), "new")
			}
		})
	}
}

// A release refuses a wait of the smoke test that is not whole seconds
// before it backs up or unpacks anything: the host runs on as it was.
func TestDeployReleaseRefusesAnInvalidWaitBeforeItChangesAnything(t *testing.T) {
	t.Parallel()
	for _, setting := range []string{"SMOKE_TLS_WAIT=1m", "SMOKE_SCRAPE_WAIT=08"} {
		t.Run(setting, func(t *testing.T) {
			t.Parallel()
			root, backup, out := upgrade{running: "v0.9.3", upgradeEnv: "FROM=v0.9.0\nSTOP=v1.0.0\n", settings: []string{setting}}.run(t)
			if !strings.Contains(out, "must be whole seconds from 0 to 86400") {
				t.Errorf("not refused for its wait:\n%s", out)
			}
			if _, err := os.Stat(backup); !os.IsNotExist(err) {
				t.Errorf("backed up before the refusal: %v", err)
			}
			if calls := composeCalls(t, root); calls != "" {
				t.Errorf("Compose was asked before the refusal:\n%s", calls)
			}
			assertFile(t, filepath.Join(root, "deploy", "OLD"), "OLD")
			assertFile(t, filepath.Join(root, "deploy", "compose", ".state", "release"), "v0.9.3\n")
		})
	}
}
