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
	// make exports its SHELLOPTS, so bash runs this with -e: grep that counts
	// none is no failure.
	signal := ""
	if d.signalAt != "" {
		signal = `case "$*" in *"` + d.signalAt + `"*) at=1 ;; *" -f -"*) at=$(grep -cF "` + d.signalAt + `" ` + log + ".in || true) ;; *) at=0 ;; esac\n" +
			`[ "$at" = 0 ] || [ -e ` + log + `.sent ] || { : >` + log + `.sent; kill -s ` + d.signal + " 0; }\n"
	}
	fail := ""
	if d.failApply != "" {
		fail = "! grep -qF '" + d.failApply + "' " + log + ".in || exit 1; "
	}
	return `echo "$*" >>` + log + `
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
	writeTestScript(t, kubectl, d.fakeKubectl(log, appliedFile))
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
	writeGoShim(t, bin, d.builds(overlay)...)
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

// builds are the overlay's folders deploy.sh builds.
func (d deployRun) builds(overlay string) []string {
	builds := []string{overlay, filepath.Join(overlay, "sandbox")}
	if !d.noPlatform {
		builds = append(builds, filepath.Join(overlay, "platform"))
	}
	return builds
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
		writeTestScript(t, filepath.Join(bin, name), script+"\n")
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
	// No process another test starts meanwhile may inherit the open file:
	// Linux runs no script that somebody still holds open for writing.
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeTestScript writes an executable for sh with body.
func writeTestScript(t *testing.T, path, body string) {
	t.Helper()
	writeTestFile(t, path, "#!/bin/sh\n"+body)
	if err := os.Chmod(path, 0o700); err != nil {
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
