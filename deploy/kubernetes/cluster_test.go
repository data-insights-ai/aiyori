// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package kubernetes_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// runCluster is cluster.sh on the example cluster overlay with version
// against a cluster that kubectl fakes, whose record names recorded (none
// when empty, unreadable when "forbidden"). It returns what kubectl was asked, one call a line, what
// it was given and the output, and fails unless the run's success is
// wantOK.
func runCluster(t *testing.T, recorded, version string, wantOK bool) (calls, applied, out string) {
	t.Helper()
	dir := t.TempDir()
	log, appliedFile, kubectl := filepath.Join(dir, "kubectl.log"), filepath.Join(dir, "applied"), filepath.Join(dir, "kubectl")
	writeTestScript(t, kubectl, `echo "$*" >>`+log+`
case "$*" in *" -f -"*) cat >>`+appliedFile+` ;; esac
case "$*" in
"-n aiyori-platform get configmap cluster-release --ignore-not-found -o jsonpath={.data.version}")
	case "`+recorded+`" in forbidden) echo "`+forbidden+`" >&2; exit 1 ;; *) echo "`+recorded+`" ;; esac ;;
esac
`)
	bin := filepath.Join(dir, "bin")
	writeGoShim(t, bin, "overlays/cluster")
	cmd := exec.CommandContext(t.Context(), "deploy/kubernetes/cluster.sh", "deploy/kubernetes/overlays/cluster", version)
	cmd.Dir = "../.."
	cmd.Env = append(os.Environ(), "KUBECTL="+kubectl, "PATH="+bin+":"+os.Getenv("PATH"))
	b, err := cmd.CombinedOutput()
	if (err == nil) != wantOK {
		t.Fatalf("cluster.sh: %v, want success %v:\n%s", err, wantOK, b)
	}
	c, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	a, err := os.ReadFile(appliedFile)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(c), string(a), string(b)
}

// The cluster's part is applied server-side, its CRDs waited for until
// Established, and only then the release recorded; on a new cluster, and
// again with the same release.
func TestClusterAppliesItsPartAndRecordsTheRelease(t *testing.T) {
	t.Parallel()
	for _, recorded := range []string{"", "v0.4.1", "v0.4.2"} {
		calls, applied, _ := runCluster(t, recorded, "v0.4.2", true)
		inOrder(t, calls, "apply --server-side -f -",
			"wait --for=condition=Established customresourcedefinition/batchsandboxes.sandbox.opensandbox.io "+
				"customresourcedefinition/pools.sandbox.opensandbox.io customresourcedefinition/sandboxsnapshots.sandbox.opensandbox.io",
			"-n aiyori-platform create configmap cluster-release --from-literal=version=v0.4.2")
		if !strings.Contains(applied, "runtimeClassName: gvisor") {
			t.Errorf("recorded %q: the overlay's floor was not applied:\n%s", recorded, calls)
		}
	}
}

// A release older than the recorded one, a record that is no version
// (also one of several lines), or one that cannot be read is refused before anything is applied: newer instances may
// use what the older CRDs lack.
func TestClusterRefusesToGoBack(t *testing.T) {
	t.Parallel()
	for recorded, want := range map[string]string{
		"v0.5.0": "newer than v0.4.2", "v0.5;x": "no vX.Y.Z", "v0.4.2\nv0.5.0": "no vX.Y.Z", "forbidden": forbidden,
	} {
		calls, _, out := runCluster(t, recorded, "v0.4.2", false)
		if !strings.Contains(out, want) || strings.Contains(calls, "apply") {
			t.Errorf("recorded %s: not refused before applying:\n%s\n%s", recorded, out, calls)
		}
	}
}

// forbidden is kubectl's error for a read the credential may not make.
const forbidden = `Error from server (Forbidden): configmaps cluster-release is forbidden`

// The cluster's part grants the instances' deployer what deploy.sh reads
// in aiyori-platform, the record of cluster.sh, and nothing more: a
// platform upgrades without an RBAC step of its own.
func TestClusterLetsTheDeployerReadItsRecord(t *testing.T) {
	t.Parallel()
	objects := render(t, "overlays/cluster")
	var role, binding *object
	for i, o := range objects {
		if o.Metadata.Name == "deployer-cluster-release" && o.Metadata.Namespace == "aiyori-platform" {
			switch o.Kind {
			case "Role":
				role = &objects[i]
			case "RoleBinding":
				binding = &objects[i]
			}
		}
	}
	if role == nil || binding == nil {
		t.Fatalf("overlays/cluster renders no Role and RoleBinding deployer-cluster-release in aiyori-platform")
	}
	want := policyRule{APIGroups: []string{""}, Resources: []string{"configmaps"}, ResourceNames: []string{"cluster-release"}, Verbs: []string{"get"}}
	if len(role.Rules) != 1 || !reflect.DeepEqual(role.Rules[0], want) {
		t.Errorf("Role deployer-cluster-release grants %+v, want only %+v", role.Rules, want)
	}
	if binding.RoleRef.Kind != "Role" || binding.RoleRef.Name != "deployer-cluster-release" || len(binding.Subjects) == 0 {
		t.Errorf("RoleBinding deployer-cluster-release binds %+v to %+v", binding.RoleRef, binding.Subjects)
	}
}
