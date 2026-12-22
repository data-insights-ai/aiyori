// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package kubernetes_test

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/base64"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"go.yaml.in/yaml/v3"
)

// testUpgradeEnv is what the release v0.2.0 the tests deploy asks of an
// upgrade, fixed so that a real release's deploy/upgrade.env does not
// change what they check.
const testUpgradeEnv = "FROM=v0.1.35\nSTOP=v0.2.0\n"

// testCluster is the oldest release of the cluster's part the release
// v0.2.0 the tests deploy runs on, its deploy/kubernetes/upgrade.env.
const testCluster = "v0.2.0"

// releaseTree lays out the repository's deploy.sh, upgrade.sh, compose/
// and tools/ under dir with testUpgradeEnv as deploy/upgrade.env, and
// testCluster as deploy/kubernetes/upgrade.env, and returns the path of
// its deploy.sh.
func releaseTree(t *testing.T, dir string) string {
	t.Helper()
	root := filepath.Join(dir, "release")
	writeTestFile(t, filepath.Join(root, "deploy", "upgrade.env"), testUpgradeEnv)
	writeTestFile(t, filepath.Join(root, "deploy", "kubernetes", "upgrade.env"), "CLUSTER="+testCluster+"\n")
	for _, p := range []string{"deploy/kubernetes/deploy.sh", "deploy/upgrade.sh", "deploy/compose", "tools"} {
		src, err := filepath.Abs(filepath.Join("../..", p))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, p)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(src, filepath.Join(root, p)); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(root, "deploy", "kubernetes", "deploy.sh")
}

// deployRun is deploy.sh on the example instance with version against a
// cluster that kubectl fakes: the namespace runs running (none when
// empty) with the manifests previous, and the Job failJob fails. It
// returns what kubectl was asked, one call a line, and the output.
type deployRun struct {
	running, previous, failJob string
	wantOK                     bool
	// noBackup takes the Job backup out of the overlay, as the production
	// overlay has none.
	noBackup bool
	// tenant is what the instance's own ConfigMap release holds, version
	// and manifests, which the tenant may have written.
	tenantRunning, tenantPrevious string
	// noPlatform deploys the instance as a namespace of its own, without
	// platform/; image is its running api's image.
	noPlatform bool
	image      string
	// noIdentity runs without BACKUP_IDENTITY, noRecipient with the
	// example overlay's backup-recipients, which holds no key.
	noIdentity, noRecipient bool
	// ageFails: the backup does not decrypt; identityKey is the public key
	// of BACKUP_IDENTITY, by default the test overlay's recipient.
	ageFails    bool
	identityKey string
	// noAttach: the credential may not attach in the instance's namespace.
	noAttach bool
	// attachDrops: the attach to the Job restore fails after the whole dump
	// was sent, as an idle connection cut while pg_restore builds indexes.
	attachDrops bool
	// restoreNotReady: the Job restore's pod does not start; restoreTimesOut:
	// it does not complete in time; signalAtReset: deploy.sh is stopped
	// (TERM) during the reset; leftoverRestore: a Job restore of an earlier
	// deploy is still running.
	restoreNotReady, restoreTimesOut, signalAtReset, leftoverRestore bool
	// cluster is the release the cluster's record names, testCluster when
	// empty, none when "-" and unreadable when "forbidden"; clusterPart
	// puts the cluster's part (sandbox/cluster) into the overlay's
	// sandbox/, as a cluster of one instance has it.
	cluster     string
	clusterPart bool
	// version is the release deployed, v0.2.0 when empty; failClose fails
	// the Job close-anonymous-polls.
	version   string
	failClose bool
	// command is rollback or restore, run in place of a deploy; noVersion
	// deploys without a version.
	command   string
	noVersion bool
	// fields are more of the record, by jsonpath (data.previous-version).
	fields map[string]string
	// signalAt sends signal to deploy.sh, as a terminal does to all it
	// runs, once at the first call whose words or manifests contain it.
	signal, signalAt string
	// auditLog is the log of the Job audit-verify, its head when empty.
	auditLog string
	// unreadable answers every read of the record with Forbidden.
	unreadable bool
	// failApply fails every apply of manifests that contain it.
	failApply string
	// env is more of deploy.sh's environment.
	env []string
}

// gzipped is s gzipped and base64-encoded, as a ConfigMap's binaryData.
func gzipped(s string) string {
	if s == "" {
		return ""
	}
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte(s))
	_ = w.Close()
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// fakeKubectl answers as the cluster of d, logs each call to log and
// appends every manifest it is given to applied.
func (d deployRun) fakeKubectl(log, applied string) string {
	record := "-n aiyori-platform get configmap release-example"
	if d.noPlatform {
		record = "-n aiyori-example get configmap release"
	}
	cluster := cmp.Or(d.cluster, testCluster)
	fields := ""
	for path, value := range d.fields {
		fields += `"` + record + ` -o jsonpath={.` + path + `}") printf %s '` + value + "' ;;\n"
	}
	if d.unreadable {
		fields = `"` + record + ` "*) echo "Error from server (Forbidden)" >&2; exit 1 ;;` + "\n"
	}
	signal := ""
	if d.signalAt != "" {
		signal = `case "$*" in *"` + d.signalAt + `"*) at=1 ;; *" -f -"*) at=$(grep -cF "` + d.signalAt + `" ` + log + ".in) ;; *) at=0 ;; esac\n" +
			`[ "$at" = 0 ] || [ -e ` + log + `.sent ] || { : >` + log + `.sent; kill -s ` + d.signal + " 0; }\n"
	}
	fail := ""
	if d.failApply != "" {
		fail = "! grep -qF '" + d.failApply + "' " + log + ".in || exit 1; "
	}
	return `#!/bin/sh
echo "$*" >>` + log + `
case "$*" in *" -f -"*) cat >` + log + `.in; cat ` + log + `.in >>` + applied + `; echo --- >>` + applied + `; ` + fail + `;; esac
` + signal + `case "$*" in
` + fields + `
"` + record + ` -o jsonpath={.data.version}") [ -n "` + d.running + `" ] && echo "` + d.running + `" ;;
"` + record + ` -o jsonpath={.binaryData.manifests\.gz}") [ -n "` + gzipped(d.previous) + `" ] && echo "` + gzipped(d.previous) + `" ;;
"` + record + ` --ignore-not-found -o name") [ -z "` + d.running + `" ] || echo configmap/release ;;
*" create configmap "*" --dry-run=client -o yaml")
	printf 'apiVersion: v1\ndata:\n'
	for a in "$@"; do case $a in --from-literal=*) a=${a#--from-literal=}; printf '  %s: "%s"\n' "${a%%=*}" "${a#*=}" ;; esac; done
	printf 'kind: ConfigMap\nmetadata:\n  name: %s\n  namespace: %s\n' "$5" "$2" ;;
*"-n aiyori-example get configmap release -o jsonpath={.data.version}") echo "` + d.tenantRunning + `" ;;
*"-n aiyori-example get configmap release -o jsonpath={.binaryData.manifests\.gz}") echo "` + gzipped(d.tenantPrevious) + `" ;;
"-n aiyori-platform get configmap cluster-release --ignore-not-found -o jsonpath={.data.version}")
	case "` + cluster + `" in -) ;; forbidden) echo "` + forbidden + `" >&2; exit 1 ;; *) echo "` + cluster + `" ;; esac ;;
"` + record + ` -o jsonpath={.data."*) ;;
*"get configmap"*) exit 1 ;;
*"get deployment/api -o jsonpath={.spec.template.spec.containers[0].image}") echo "` + d.image + `" ;;
*"get deployment/"*" -o jsonpath={.spec.replicas}") echo 2 ;;
*"logs job/audit-verify") printf '%s\n' '` + cmp.Or(d.auditLog, "7:1:ab01:1") + `' ;;
*"wait --for=condition=complete job/` + d.failJob + ` "*) exit 1 ;;
*"wait --for=condition=complete job/close-anonymous-polls "*) [ -z "` + map[bool]string{true: "fail"}[d.failClose] + `" ] || exit 1 ;;
*"get pod "*) ;;
*"get secret redis-users-acl"*) echo acl ;;
*"exec job/restore"*" -- cat /backups/last/database.dump.age") echo dump ;;
*"wait --for=jsonpath={.status.ready}=1 job/restore --timeout"*) [ -z "` + map[bool]string{true: "no"}[d.restoreNotReady] + `" ] || exit 1 ;;
*"wait --for=condition=complete job/restore --timeout"*) [ -z "` + map[bool]string{true: "no"}[d.restoreTimesOut] + `" ] || exit 1 ;;
*"wait --for=condition=complete job -l aiyori.io/job=reset"*) [ -z "` + map[bool]string{true: "kill"}[d.signalAtReset] + `" ] || kill -TERM $PPID ;;
*"get job restore --ignore-not-found -o name") [ -z "` + map[bool]string{true: "left"}[d.leftoverRestore] + `" ] || echo job.batch/restore ;;
*"get job restore -o jsonpath="*) [ -z "` + map[bool]string{true: "left"}[d.leftoverRestore] + `" ] || echo 1// ;;
*"attach -i job/restore -c restore") cat >/dev/null; [ -z "` + map[bool]string{true: "drop"}[d.attachDrops] + `" ] || exit 1 ;;
*"attach -i job/restore"*) cat >/dev/null ;;
*"auth can-i "*" pods/attach "*) [ -z "` + map[bool]string{true: "no"}[d.noAttach] + `" ] || exit 1 ;;
esac
exit 0
`
}

func (d deployRun) run(t *testing.T) (calls, out string) {
	calls, out, _ = d.runApplying(t)
	return calls, out
}

// runApplying is run that also returns every manifest kubectl was given.
func (d deployRun) runApplying(t *testing.T) (calls, out, applied string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(dir, "overlay")
	writeTestOverlay(t, overlay, d.noBackup, d.noPlatform, d.noRecipient)
	if d.clusterPart {
		withClusterPart(t, overlay)
	}
	log, appliedFile := filepath.Join(dir, "kubectl.log"), filepath.Join(dir, "applied")
	kubectl := filepath.Join(dir, "kubectl")
	writeTestFile(t, kubectl, d.fakeKubectl(log, appliedFile))
	if err := os.Chmod(kubectl, 0o700); err != nil {
		t.Fatal(err)
	}
	args := []string{overlay, cmp.Or(d.version, "v0.2.0")}
	if d.command != "" {
		args = []string{d.command, overlay}
	} else if d.noVersion {
		args = args[:1]
	}
	cmd := exec.CommandContext(t.Context(), releaseTree(t, dir), args...)
	cmd.Dir = "../.."
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	tmp := filepath.Join(dir, "tmp")
	if err := os.Mkdir(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	defer empty(t, tmp)
	identity, bin := filepath.Join(dir, "identity"), filepath.Join(dir, "bin")
	d.writeShims(t, bin, identity)
	cmd.Env = append(append(os.Environ(), "KUBECTL="+kubectl, "PATH="+bin+":"+os.Getenv("PATH"), "TMPDIR="+tmp), d.env...)
	if !d.noIdentity {
		cmd.Env = append(cmd.Env, "BACKUP_IDENTITY="+identity)
	}
	b, err := cmd.CombinedOutput()
	if (err == nil) != d.wantOK {
		t.Fatalf("deploy.sh: %v, want success %v:\n%s", err, d.wantOK, b)
	}
	c, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	a, err := os.ReadFile(appliedFile)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if left, err := os.ReadFile(filepath.Join(dir, "release", "deploy", "kubernetes", ".state", "deploy.log")); err == nil {
		b = append(b, left...)
	}
	return string(c), string(b), string(a)
}

// writeShims writes the identity file and puts age, age-keygen and mktemp
// into bin. age decrypts as the identity's holder would: the fake dump is
// plaintext.
func (d deployRun) writeShims(t *testing.T, bin, identity string) {
	t.Helper()
	writeTestFile(t, identity, "AGE-SECRET-KEY-TEST\n")
	for name, script := range map[string]string{
		"age":        map[bool]string{false: "cat", true: "exit 1"}[d.ageFails],
		"age-keygen": "echo " + cmp.Or(d.identityKey, "age1test"),
		// macOS' mktemp does not read TMPDIR without a template.
		"mktemp": `[ "$*" = -d ] && exec /usr/bin/mktemp -d "$TMPDIR/tmp.XXXXXX"; exec /usr/bin/mktemp "$@"`,
	} {
		writeTestFile(t, filepath.Join(bin, name), "#!/bin/sh\n"+script+"\n")
		if err := os.Chmod(filepath.Join(bin, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

// empty checks that deploy.sh left nothing in its directory for temporary
// files: generated keys and decrypted dumps pass through it.
func empty(t *testing.T, dir string) {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(dir, "tmp.*"))
	if err != nil || len(left) != 0 {
		t.Errorf("left behind: %v, %v", left, err)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// appendTestFile adds content to the end of the file at path.
func appendTestFile(t *testing.T, path, content string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, string(b)+content)
}

// inOrder fails unless each step is in calls after the one before.
func inOrder(t *testing.T, calls string, steps ...string) {
	t.Helper()
	at := 0
	for _, s := range steps {
		i := strings.Index(calls[at:], s)
		if i < 0 {
			t.Fatalf("no %q after the steps before it in:\n%s", s, calls)
		}
		at += i + len(s)
	}
}

// An upgrade across STOP runs the whole sequence as Jobs: the keys the
// store lacks, provisioning in the platform's namespace, the stop, the backup, migrate, rekey, the
// Deployments, the audit chain against the kept head, the first admin,
// and the record of the release.
func TestDeployRunsTheUpgradeSequence(t *testing.T) {
	t.Parallel()
	calls, _, applied := deployRun{running: "v0.1.35", previous: previousRelease, wantOK: true}.runApplying(t)
	inOrder(t, calls,
		"-n aiyori-platform get configmap release-example -o jsonpath={.data.version}",
		"apply --server-side -f -", "-n aiyori-example-sandbox-system rollout status deployment/opensandbox-controller",
		"apply --server-side -l !aiyori.io/job,aiyori.io/after-migrate!=true -f -",
		"wait --for=condition=Ready pushsecret/keys", "wait --for=condition=Ready externalsecret --all",
		"rollout restart deployment/redis",
		"-n aiyori-platform wait --for=condition=complete job -l aiyori.io/job=provision,aiyori.io/instance=example",
		"scale deployment/api deployment/work --replicas=0",
		"wait --for=condition=complete job/backup",
		"wait --for=condition=complete job/migrate",
		"wait --for=condition=complete job/rekey",
		"apply --server-side --force-conflicts -l !aiyori.io/job -f -",
		"rollout status deployment/web",
		"wait --for=condition=complete job/audit-verify", "logs job/audit-verify",
		"wait --for=condition=complete job/first-admin")
	record := lastRecord(t, applied)
	for key, want := range map[string]string{"version": "v0.2.0", "audit-head": "7:1:ab01:1", "previous-version": "v0.1.35", "previous-stopped": "yes"} {
		if record.Data[key] != want {
			t.Errorf("recorded %s %q, want %q", key, record.Data[key], want)
		}
	}
	if record.Metadata.Name != "release-example" || record.Metadata.Namespace != "aiyori-platform" ||
		record.unzipped(t, "previous-manifests.gz") != previousRelease || !strings.Contains(record.unzipped(t, "manifests.gz"), "kind: Deployment") {
		t.Errorf("record %+v", record.Metadata)
	}
}

// record is the ConfigMap deploy.sh keeps of a deploy.
type record struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name      string `yaml:"name"`
		Namespace string `yaml:"namespace"`
	} `yaml:"metadata"`
	Data       map[string]string `yaml:"data"`
	BinaryData map[string]string `yaml:"binaryData"`
}

// lastRecord is the record as deploy.sh applied it last.
func lastRecord(t *testing.T, applied string) record {
	t.Helper()
	var last record
	for doc := range strings.SplitSeq(applied, "\n---\n") {
		if strings.Contains(doc, "\n  manifests.gz: ") {
			last = record{}
			if err := yaml.Unmarshal([]byte(doc), &last); err != nil {
				t.Fatal(err)
			}
		}
	}
	if last.Kind != "ConfigMap" {
		t.Fatal("deploy.sh wrote no record")
	}
	return last
}

// unzipped is one of the manifests the record holds.
func (r record) unzipped(t *testing.T, key string) string {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(r.BinaryData[key])
	if err != nil || len(b) == 0 {
		t.Fatalf("%s: %q, %v", key, r.BinaryData[key], err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// A namespace that runs STOP or later keeps its roles running.
func TestDeployKeepsTheRolesRunningPastStop(t *testing.T) {
	t.Parallel()
	calls, _ := deployRun{running: "v0.3.0", wantOK: true}.run(t)
	if strings.Contains(calls, "scale") {
		t.Errorf("stopped the roles:\n%s", calls)
	}
}

// A namespace older than FROM is refused before anything is applied.
func TestDeployRefusesAReleaseTooOld(t *testing.T) {
	t.Parallel()
	calls, out := deployRun{running: "v0.1.9"}.run(t)
	if !strings.Contains(out, "older than") || strings.Contains(calls, "apply") {
		t.Errorf("not refused before applying:\n%s\n%s", out, calls)
	}
}

// Kubernetes takes releases only: a pre-release (beta or candidate)
// deploys to a Compose host (deploy/OPERATIONS.md, Pre-releases), as
// CLUSTER names a release that a cluster's part at its pre-release does
// not satisfy. It is refused before anything is read or applied.
func TestDeployRefusesAPreRelease(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"v0.2.0-beta.1", "v0.2.0-rc.1"} {
		calls, out := deployRun{version: version}.run(t)
		if !strings.Contains(out, "usage:") || calls != "" {
			t.Errorf("%s not refused before kubectl:\n%s\n%s", version, out, calls)
		}
	}
	_, _, out := runCluster(t, "", "v0.4.2-beta.1", false)
	if !strings.Contains(out, "usage:") {
		t.Errorf("cluster.sh took a beta:\n%s", out)
	}
	_, _, out = runCluster(t, "", "v0.4.2-rc.1", false)
	if !strings.Contains(out, "usage:") {
		t.Errorf("cluster.sh took a candidate:\n%s", out)
	}
}

// A failure after the stop restores the backup's database, then applies
// the release before again. The Job restore-check checks the checksums
// and the whole dump, decrypted here, and the Job restore is ready before
// the reset drops the database; then the dump is streamed into it.
func TestDeployGoesBackWhenAJobFails(t *testing.T) {
	t.Parallel()
	calls, out := deployRun{running: "v0.1.35", previous: previousRelease, failJob: "rekey"}.run(t)
	inOrder(t, calls, "wait --for=condition=complete job/rekey",
		"apply --server-side -l aiyori.io/job=restore-check -f -", "attach -i job/restore-check -c restore-check",
		"wait --for=condition=complete job/restore-check", "delete job restore-check restore --ignore-not-found",
		"apply --server-side -l aiyori.io/job=restore -f -", "wait --for=jsonpath={.status.ready}=1 job/restore ",
		"-n aiyori-platform wait --for=condition=complete job -l aiyori.io/job=reset,aiyori.io/instance=example",
		"attach -i job/restore -c restore", "wait --for=condition=complete job/restore ",
		"apply --server-side --force-conflicts -l !aiyori.io/job -f -", "rollout status deployment/web")
	if !strings.Contains(out, "rolled back; the release before runs again") || strings.Contains(calls, "create configmap release") {
		t.Errorf("did not go back:\n%s", out)
	}
}

// The way back to a release that knows no anonymous poll (its recorded
// manifests hold no Job close-anonymous-polls) closes every open one
// first, with the failed release's Job; a closing that fails never stops
// it. After a restore the database holds none of the failed release's,
// and a release before that knows them keeps them open.
func TestDeployGoesBackClosingAnonymousPolls(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		d     deployRun
		close bool
	}{
		"the release before knows none":   {deployRun{running: "v0.4.7", previous: previousRelease, failJob: "rekey"}, true},
		"the closing fails":               {deployRun{running: "v0.4.7", previous: previousRelease, failJob: "rekey", failClose: true}, true},
		"the release before knows them":   {deployRun{running: "v0.5.0", previous: knowing, failJob: "rekey", version: "v0.5.1"}, false},
		"the database came from a backup": {deployRun{running: "v0.1.35", previous: previousRelease, failJob: "rekey"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			calls, out := c.d.run(t)
			if !strings.Contains(out, "rolled back; the release before runs again") {
				t.Fatalf("did not go back:\n%s", out)
			}
			closed := strings.Contains(calls, "apply --server-side -l aiyori.io/job=close-anonymous-polls -f -")
			if closed != c.close {
				t.Fatalf("closed the anonymous polls %v, want %v:\n%s", closed, c.close, calls)
			}
			// The api and the work role stop before the Job, so no poll is
			// made or voted on after it; the switch scales them up again.
			if c.close {
				inOrder(t, calls, "wait --for=condition=complete job/rekey", "scale deployment/api deployment/work --replicas=0",
					"apply --server-side -l aiyori.io/job=close-anonymous-polls -f -",
					"wait --for=condition=complete job/close-anonymous-polls --timeout=10m",
					"apply --server-side --force-conflicts -l !aiyori.io/job -f -")
			}
		})
	}
}

// Deploying a release before anonymous polls over one that knows them
// closes every open one first, with the running release's recorded Job,
// before the stop and migrate.
func TestDeployToAReleaseBeforeAnonymousPollsClosesThemFirst(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		d     deployRun
		close bool
	}{
		"from a release that knows them": {deployRun{running: "v0.5.0", previous: knowing, version: "v0.4.7", wantOK: true}, true},
		"to a release that knows them":   {deployRun{running: "v0.5.1", previous: knowing, version: "v0.5.0", wantOK: true}, false},
	} {
		t.Run(name, func(t *testing.T) {
			calls, _ := c.d.run(t)
			closed := strings.Contains(calls, "wait --for=condition=complete job/close-anonymous-polls")
			if closed != c.close {
				t.Fatalf("closed the anonymous polls %v, want %v:\n%s", closed, c.close, calls)
			}
			if c.close {
				inOrder(t, calls, "scale deployment/api deployment/work --replicas=0",
					"apply --server-side -l aiyori.io/job=close-anonymous-polls -f -",
					"wait --for=condition=complete job/close-anonymous-polls --timeout=10m", "wait --for=condition=complete job/migrate")
			}
		})
	}
}

// An attach cut after the whole dump was sent leaves the restore at work:
// the Job is waited for, not deleted, and the way back goes on.
func TestDeployWaitsForARestoreWhoseAttachEnded(t *testing.T) {
	t.Parallel()
	calls, out := deployRun{running: "v0.1.35", previous: previousRelease, failJob: "rekey", attachDrops: true}.run(t)
	inOrder(t, calls, "attach -i job/restore -c restore", "wait --for=condition=complete job/restore --timeout=30m",
		"apply --server-side --force-conflicts -l !aiyori.io/job -f -")
	if _, after, _ := strings.Cut(calls, "attach -i job/restore -c restore"); strings.Contains(after, "delete job restore-check restore") ||
		!strings.Contains(out, "rolled back; the release before runs again") {
		t.Errorf("deleted the restore or did not go back:\n%s\n%s", out, calls)
	}
}

// A backup that does not decrypt stops the way back before the reset:
// the database stays as migrate left it, the Job restore is never
// created, and restore-check is deleted rather than left waiting on the
// volume.
func TestDeployKeepsTheDatabaseWhenTheBackupDoesNotDecrypt(t *testing.T) {
	t.Parallel()
	calls, out := deployRun{running: "v0.1.35", previous: previousRelease, failJob: "rekey", ageFails: true}.run(t)
	inOrder(t, calls, "exec job/restore-check -c restore-check -- cat", "delete job restore-check restore --ignore-not-found")
	if strings.Contains(calls, "aiyori.io/job=reset") || strings.Contains(calls, "aiyori.io/job=restore -f") || !strings.Contains(out, "the restore failed") {
		t.Errorf("reset or attached without a backup that decrypts:\n%s\n%s", out, calls)
	}
}

// The Job backup encrypts to the overlay's age keys: an overlay without
// one is refused, and so is a stop without the identity that a failure
// would decrypt the backup with, with an identity of another key, or with
// a credential that may not attach to the restore, or while a restore of an
// earlier deploy is unfinished; all before anything changes.
func TestDeployRefusesABackupItCouldNotRestore(t *testing.T) {
	t.Parallel()
	calls, out := deployRun{running: "v0.1.35", noRecipient: true}.run(t)
	if !strings.Contains(out, "no age public key") || strings.Contains(calls, "apply") {
		t.Errorf("not refused without a key:\n%s\n%s", out, calls)
	}
	calls, out = deployRun{running: "v0.1.35", noIdentity: true}.run(t)
	if !strings.Contains(out, "BACKUP_IDENTITY") || strings.Contains(calls, "apply") {
		t.Errorf("not refused without the identity:\n%s\n%s", out, calls)
	}
	calls, out = deployRun{running: "v0.1.35", identityKey: "age1other"}.run(t)
	if !strings.Contains(out, "none of the ConfigMap backup-recipients") || strings.Contains(calls, "apply") {
		t.Errorf("not refused with another identity:\n%s\n%s", out, calls)
	}
	calls, out = deployRun{running: "v0.1.35", leftoverRestore: true}.run(t)
	if !strings.Contains(out, "the Job restore of an earlier way back is still running") ||
		strings.Contains(calls, "apply") || strings.Contains(calls, "delete job") {
		t.Errorf("went on past an earlier restore:\n%s\n%s", out, calls)
	}
	calls, out = deployRun{running: "v0.1.35", noAttach: true}.run(t)
	if !strings.Contains(out, "may not get pods/attach in aiyori-example") || strings.Contains(calls, "apply") {
		t.Errorf("not refused without the right to attach:\n%s\n%s", out, calls)
	}
}

// An overlay without the Job backup is refused across STOP unless the
// operator states the database's backup was taken; a failure after the
// stop then leaves the roles stopped for its restore.
func TestDeployAcrossStopWithoutTheBackupJob(t *testing.T) {
	t.Parallel()
	calls, out := deployRun{running: "v0.1.35", noBackup: true}.run(t)
	if !strings.Contains(out, "BACKUP_TAKEN=yes") || strings.Contains(calls, "scale") {
		t.Errorf("not refused before the stop:\n%s\n%s", out, calls)
	}
	calls, out = deployRun{running: "v0.1.35", previous: previousRelease, failJob: "migrate", noBackup: true, env: []string{"BACKUP_TAKEN=yes"}}.run(t)
	if !strings.Contains(out, "stay stopped") || strings.Contains(calls, "--force-conflicts") {
		t.Errorf("went back onto the newer schema:\n%s\n%s", out, calls)
	}
}

// previousRelease is the manifests the platform recorded for the release
// before.
const previousRelease = "kind: ConfigMap\nmetadata:\n  name: recorded-by-the-platform\n  namespace: aiyori-example\n"

// knowing is the record of a release that knows anonymous polls: its
// manifests hold the Job close-anonymous-polls.
const knowing = previousRelease + "---\nkind: Job\nmetadata:\n  name: close-anonymous-polls\n  namespace: aiyori-example\n" +
	"  labels:\n    aiyori.io/job: close-anonymous-polls\n"

// A ConfigMap release in the instance's namespace, which its tenant can
// write, steers neither the plan nor the way back: the record is the
// platform's, and what the tenant planted is never applied.
func TestDeployTrustsOnlyThePlatformsRecord(t *testing.T) {
	t.Parallel()
	planted := "kind: Pod\nmetadata:\n  name: planted\n  namespace: aiyori-platform\n"
	calls, out, applied := deployRun{running: "v0.1.35", previous: previousRelease, failJob: "rekey",
		tenantRunning: "v0.2.0", tenantPrevious: planted}.runApplying(t)
	if !strings.Contains(calls, "scale deployment/api deployment/work --replicas=0") {
		t.Errorf("the tenant's version steered the plan:\n%s", calls)
	}
	if strings.Contains(calls, "-n aiyori-example get configmap release -o jsonpath={.binaryData") ||
		strings.Contains(applied, "planted") || !strings.Contains(applied, "recorded-by-the-platform") {
		t.Errorf("did not go back to the platform's record:\n%s\n%s", out, applied)
	}
}

// A recorded release whose manifests leave the instance's namespaces, or
// whose version is no vX.Y.Z, is refused: the first is never applied,
// the second stops the deploy before anything is.
func TestDeployRefusesARecordItCannotTrust(t *testing.T) {
	t.Parallel()
	escaping := previousRelease + "---\nkind: ClusterRoleBinding\nmetadata:\n  name: escaping\n"
	_, out, applied := deployRun{running: "v0.1.35", previous: escaping, failJob: "rekey"}.runApplying(t)
	if strings.Contains(applied, "escaping") || !strings.Contains(out, "the recorded release before is refused") {
		t.Errorf("applied a record outside the instance:\n%s", out)
	}
	calls, out := deployRun{running: "v0.1.35;x"}.run(t)
	if !strings.Contains(out, "the recorded release is no vX.Y.Z") || strings.Contains(calls, "apply") {
		t.Errorf("not refused before applying:\n%s\n%s", out, calls)
	}
}

// A failure after the stop but before migrate leaves the database as it
// was: the api and the work role start again at their replicas.
func TestDeployStartsTheRolesAgainWhenTheBackupFails(t *testing.T) {
	t.Parallel()
	calls, out := deployRun{running: "v0.1.35", failJob: "backup"}.run(t)
	inOrder(t, calls, "scale deployment/api deployment/work --replicas=0", "wait --for=condition=complete job/backup",
		"scale deployment/api --replicas=2", "scale deployment/work --replicas=2")
	if !strings.Contains(out, "nothing was migrated") || strings.Contains(calls, "job/migrate") {
		t.Errorf("did not start the roles again:\n%s", out)
	}
}

// A namespace deployed before the record runs the release its api's
// image is tagged with: 0.3.0, which testUpgradeEnv's STOP=v0.2.0 does
// not stop.
func TestDeployReadsTheReleaseOfAnUnrecordedNamespaceFromItsImage(t *testing.T) {
	t.Parallel()
	image := "ghcr.io/data-insights-ai/aiyori:v0.3.0@sha256:" + strings.Repeat("1", 64)
	calls, _ := deployRun{noPlatform: true, image: image, wantOK: true}.run(t)
	if strings.Contains(calls, "scale") {
		t.Errorf("stopped a namespace that runs v0.3.0:\n%s", calls)
	}
}

// An image pinned by digest alone, as OPERATIONS installs it, names no
// release: the operator states it (RUNNING), and 0.3.0, not older than
// testUpgradeEnv's STOP=v0.2.0, is not stopped.
// Without it the upgrade takes the safe side and stops the release
// before; nothing the release writes itself decides that.
func TestDeployTakesTheReleaseOfADigestPinnedNamespaceFromTheOperator(t *testing.T) {
	t.Parallel()
	image := "ghcr.io/data-insights-ai/aiyori@sha256:" + strings.Repeat("1", 64)
	calls, _ := deployRun{noPlatform: true, image: image, wantOK: true, env: []string{"RUNNING="}}.run(t)
	if !strings.Contains(calls, "scale deployment/api deployment/work --replicas=0") {
		t.Errorf("did not stop a namespace of an unknown release:\n%s", calls)
	}
	calls, _ = deployRun{noPlatform: true, image: image, wantOK: true, env: []string{"RUNNING=v0.3.0"}}.run(t)
	if strings.Contains(calls, "scale") {
		t.Errorf("stopped a namespace that runs v0.3.0:\n%s", calls)
	}
}

// writeTestOverlay writes the instance's overlay at overlay with an API
// server address of its own, which deploy.sh asks for, and without the
// Job backup when noBackup.
func writeTestOverlay(t *testing.T, overlay string, noBackup, noPlatform, noRecipient bool) {
	t.Helper()
	subs := []string{"", "sandbox", "platform"}
	if noPlatform {
		subs = subs[:2]
	}
	for _, sub := range subs {
		target, err := filepath.Abs(filepath.Join("overlays/instance", sub))
		if err != nil {
			t.Fatal(err)
		}
		rel, err := filepath.Rel(filepath.Join(overlay, sub), target)
		if err != nil {
			t.Fatal(err)
		}
		if sub == "platform" {
			writeTestFile(t, filepath.Join(overlay, sub, "kustomization.yaml"), "resources: ["+rel+"]\n")
			continue
		}
		cidr := map[string]string{"": "/spec/egress/1/to/0/ipBlock/cidr", "sandbox": "/spec/egress/0/to/0/ipBlock/cidr"}[sub]
		name := map[string]string{"": "^sandboxes-(offline|internet)-execd-egress$", "sandbox": "kubernetes-api-egress"}[sub]
		writeTestFile(t, filepath.Join(overlay, sub, "kustomization.yaml"), "resources: ["+rel+"]\npatches:\n"+
			"  - patch: |-\n      - { op: replace, path: "+cidr+", value: 10.0.0.11/32 }\n    target: { kind: NetworkPolicy, name: '"+name+"' }\n"+
			map[bool]string{true: "  - patch: '{ apiVersion: batch/v1, kind: Job, metadata: { name: backup }, $patch: delete }'\n"}[noBackup && sub == ""])
		if sub == "" && !noRecipient {
			writeTestFile(t, filepath.Join(overlay, "backup-recipients.txt"), "# the operator's key\nage1test\n")
			appendTestFile(t, filepath.Join(overlay, "kustomization.yaml"),
				"configMapGenerator:\n  - { name: backup-recipients, behavior: replace, files: [backup-recipients.txt] }\n")
		}
	}
}

// afterReset is what kubectl was asked once the reset began.
func afterReset(t *testing.T, calls string) string {
	t.Helper()
	_, after, ok := strings.Cut(calls, "wait --for=condition=complete job -l aiyori.io/job=reset")
	if !ok {
		t.Fatalf("no reset in:\n%s", calls)
	}
	return after
}

// After the reset dropped the database, a restore that does not complete
// in time, or an interrupted deploy.sh, leaves the Jobs reset and restore
// as they are and says how to follow the restore; nothing deletes them.
func TestDeployLeavesTheRestoreOnceTheDatabaseIsDropped(t *testing.T) {
	t.Parallel()
	for want, d := range map[string]deployRun{
		"the restore did not complete": {running: "v0.1.35", previous: previousRelease, failJob: "rekey", restoreTimesOut: true},
		"deploy.sh was interrupted":    {running: "v0.1.35", previous: previousRelease, failJob: "rekey", signalAtReset: true},
	} {
		calls, out := d.run(t)
		if after := afterReset(t, calls); strings.Contains(after, "delete job") ||
			!strings.Contains(out, want+" once the reset had started") || !strings.Contains(out, "wait --for=condition=complete job/restore") {
			t.Errorf("%s: deleted a Job after the reset or said nothing:\n%s\n%s", want, out, calls)
		}
	}
}

// A restore whose pod does not start fails the way back before the reset:
// nothing is dropped and both Jobs are deleted.
func TestDeployDropsNothingWhenTheRestoreDoesNotStart(t *testing.T) {
	t.Parallel()
	calls, out := deployRun{running: "v0.1.35", previous: previousRelease, failJob: "rekey", restoreNotReady: true}.run(t)
	inOrder(t, calls, "wait --for=jsonpath={.status.ready}=1 job/restore --timeout", "delete job restore-check restore --ignore-not-found")
	if strings.Contains(calls, "aiyori.io/job=reset") || !strings.Contains(out, "nothing was dropped") {
		t.Errorf("reset without a restore ready:\n%s\n%s", out, calls)
	}
}

// An instance whose overlay leaves the cluster's part to the platform is
// refused before anything is applied while the cluster's record is older
// than CLUSTER, missing or no version (also one of several lines), and
// deploys on a cluster that is newer. A record it may not read is refused
// with kubectl's error, not as a cluster that cluster.sh has to bring up.
func TestDeployNeedsTheClusterPartOfItsRelease(t *testing.T) {
	t.Parallel()
	for _, cluster := range []string{"v0.1.35", "-", "v0.2;x", "v0.1.35\nv0.3.0"} {
		calls, out := deployRun{running: "v0.1.35", cluster: cluster}.run(t)
		if !strings.Contains(out, "deploy/kubernetes/cluster.sh <cluster overlay> v0.2.0") || strings.Contains(calls, "apply") {
			t.Errorf("cluster %s: not refused before applying:\n%s\n%s", cluster, out, calls)
		}
	}
	calls, out := deployRun{running: "v0.1.35", cluster: "forbidden"}.run(t)
	if !strings.Contains(out, forbidden) || !strings.Contains(out, "cannot be read") ||
		strings.Contains(out, "cluster.sh <cluster overlay>") || strings.Contains(calls, "apply") {
		t.Errorf("an unreadable record not refused as such:\n%s\n%s", out, calls)
	}
	deployRun{running: "v0.3.0", cluster: "v0.3.1", wantOK: true}.run(t)
}

// A cluster of one instance, whose overlay holds the cluster's part,
// applies it itself and needs no record.
func TestDeployAppliesTheClusterPartItHolds(t *testing.T) {
	t.Parallel()
	calls, _, applied := deployRun{running: "v0.3.0", noPlatform: true, cluster: "-", clusterPart: true, wantOK: true}.runApplying(t)
	if strings.Contains(calls, "cluster-release") || !strings.Contains(applied, "name: batchsandboxes.sandbox.opensandbox.io") {
		t.Errorf("read the cluster's record or did not apply the CRDs:\n%s", calls)
	}
}

// withClusterPart adds the cluster's part (sandbox/cluster) to the
// overlay's sandbox/, as a cluster of one instance has it.
func withClusterPart(t *testing.T, overlay string) {
	t.Helper()
	sandbox := filepath.Join(overlay, "sandbox", "kustomization.yaml")
	b, err := os.ReadFile(sandbox)
	if err != nil {
		t.Fatal(err)
	}
	part, err := filepath.Abs("sandbox/cluster")
	if err != nil {
		t.Fatal(err)
	}
	if part, err = filepath.Rel(filepath.Dir(sandbox), part); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, sandbox, strings.Replace(string(b), "resources: [", "resources: ["+part+", ", 1))
}
