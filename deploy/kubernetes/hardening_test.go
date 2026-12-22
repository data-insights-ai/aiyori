// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package kubernetes_test

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/deploy/compose/composefile"
)

var (
	// goImage is the image of a Go program, our roles and web (Caddy), by any
	// name an overlay gives it.
	goImage     = regexp.MustCompile(`(^|/)aiyori(-web)?([:@]|$)`)
	pinnedImage = regexp.MustCompile(`^[a-z0-9._/-]+(:[\w.-]+)?@sha256:[0-9a-f]{64}$`)
	// ownImage is an image this repository builds, as base names it for an
	// overlay to set, or as `make image` tags it for the dev overlay.
	ownImage = regexp.MustCompile(`^aiyori(-web|-postgres)?(:dev)?$`)
)

// Every container of every build runs as compose.yaml's services do:
// non-root, read-only root file system, every capability dropped, no
// privilege escalation, seccomp RuntimeDefault, an image by digest, and
// bounded resources (hardening_test.go of deploy/compose).
func TestEveryWorkloadIsHardened(t *testing.T) {
	t.Parallel()
	for _, b := range builds {
		for _, w := range workloads(t, b) {
			t.Run(b+"/"+w.name, func(t *testing.T) {
				t.Parallel()
				checkPod(t, w.name, w.pod)
				for _, c := range slices.Concat(w.pod.Containers, w.pod.InitContainers) {
					checkContainer(t, b, c)
				}
			})
		}
	}
}

// callsKubernetes are the workloads that call the Kubernetes API, with the
// account whose Roles sandbox_test.go keeps to its namespace.
var callsKubernetes = map[string]string{
	"opensandbox-1": "opensandbox", "opensandbox-2": "opensandbox",
	"opensandbox-internet-1": "opensandbox-internet", "opensandbox-internet-2": "opensandbox-internet",
	"opensandbox-controller": "opensandbox-controller",
}

// holdsToken says whether a pod gets its account's token, mounted by the
// kubelet or projected into a volume.
func holdsToken(p podSpec) bool {
	if p.AutomountServiceAccountToken == nil || *p.AutomountServiceAccountToken {
		return true
	}
	return slices.ContainsFunc(p.Volumes, func(v volume) bool {
		return v.Projected != nil && slices.ContainsFunc(v.Projected.Sources, func(s projection) bool { return s.ServiceAccountToken != nil })
	})
}

func checkPod(t *testing.T, name string, p podSpec) {
	t.Helper()
	if p.HostNetwork || p.HostPID || p.HostIPC {
		t.Error("shares a namespace of the node")
	}
	if account, calls := callsKubernetes[name]; calls != holdsToken(p) || (calls && p.ServiceAccountName != account) {
		t.Errorf("token %v, account %q; only the OpenSandbox servers call the Kubernetes API, each as its account",
			p.AutomountServiceAccountToken, p.ServiceAccountName)
	}
	s := p.SecurityContext
	if s.RunAsNonRoot == nil || !*s.RunAsNonRoot || s.RunAsUser == nil || *s.RunAsUser == 0 {
		t.Error("the pod may run as root")
	}
	if s.SeccompProfile.Type != "RuntimeDefault" {
		t.Errorf("pod seccomp profile %q, want RuntimeDefault", s.SeccompProfile.Type)
	}
	for _, v := range p.Volumes {
		if v.HostPath != nil {
			t.Errorf("volume %s mounts a path of the node", v.Name)
		}
	}
}

func checkContainer(t *testing.T, build string, c container) {
	t.Helper()
	s := c.SecurityContext
	switch {
	case s.ReadOnlyRootFilesystem == nil || !*s.ReadOnlyRootFilesystem:
		t.Errorf("%s: root file system is writable", c.Name)
	case s.AllowPrivilegeEscalation == nil || *s.AllowPrivilegeEscalation:
		t.Errorf("%s: privilege escalation is allowed", c.Name)
	case s.Privileged == nil || *s.Privileged:
		t.Errorf("%s: privileged", c.Name)
	case s.RunAsNonRoot == nil || !*s.RunAsNonRoot:
		t.Errorf("%s: may run as root", c.Name)
	case !slices.Equal(s.Capabilities.Drop, []string{"ALL"}) || len(s.Capabilities.Add) > 0:
		t.Errorf("%s: capabilities drop %v add %v, want drop [ALL]", c.Name, s.Capabilities.Drop, s.Capabilities.Add)
	case s.SeccompProfile.Type != "RuntimeDefault":
		t.Errorf("%s: seccomp profile %q", c.Name, s.SeccompProfile.Type)
	}
	// A production overlay names every image by digest, its own included.
	if !pinnedImage.MatchString(c.Image) && (build == "overlays/production" || !ownImage.MatchString(c.Image)) {
		t.Errorf("%s: image %q is not pinned by digest", c.Name, c.Image)
	}
	for _, r := range []map[string]string{c.Resources.Requests, c.Resources.Limits} {
		if r["cpu"] == "" || r["memory"] == "" {
			t.Errorf("%s: resources %+v, want requests and limits of cpu and memory", c.Name, c.Resources)
		}
	}
	if len(c.EnvFrom) > 0 {
		t.Errorf("%s: envFrom; name each variable, so parity with Compose holds", c.Name)
	}
	if goImage.MatchString(c.Image) {
		checkGoMemoryLimit(t, c)
	}
}

// Every workload's DATABASE_URL verifies PostgreSQL against the internal
// CA and logs in by certificate, the rule Compose keeps.
func TestDatabaseIsReachedOverVerifiedTLS(t *testing.T) {
	t.Parallel()
	eachWorkload(t, func(name string, w workload) {
		for _, c := range w.pod.Containers {
			for _, problem := range composefile.DatabaseURLProblems(env(c)) {
				t.Errorf("%s: %v", name, problem)
			}
		}
	})
}

// A key, key-encryption key or password is a file of a mounted Secret,
// never the environment's text or a secretKeyRef, as on Compose; a
// certificate's key is a file of its certificate Secret (/run/certs,
// /run/db-certs).
func TestKeysComeOnlyFromSecretFiles(t *testing.T) {
	t.Parallel()
	secret := regexp.MustCompile(`(_KEY|_KEK|_KEYS_OLDER|_KEKS_OLDER|PASSWORD|_SECRET)$`)
	eachWorkload(t, func(name string, w workload) {
		mounted := secretPaths(w.pod)
		for _, c := range w.pod.Containers {
			for variable, value := range env(c) {
				if secret.MatchString(variable) && !strings.HasPrefix(value, "/run/certs/") && !strings.HasPrefix(value, "/run/db-certs/") {
					t.Errorf("%s: %s is set in the environment; mount it as %s_FILE", name, variable, variable)
				}
				file, isFile := strings.CutSuffix(variable, "_FILE")
				path, isSecret := strings.CutPrefix(value, "/run/secrets/")
				if isFile && secret.MatchString(file) && (!isSecret || !slices.Contains(mounted, path)) {
					t.Errorf("%s: %s is %q, not a secret the pod mounts", name, variable, value)
				}
				if value == "elsewhere" {
					t.Errorf("%s: %s comes from something other than a ConfigMap or a file", name, variable)
				}
			}
		}
	})
}

// secretPaths are the files of a pod's projected Secrets, under
// /run/secrets; each is the Secret named after it with dashes, holding it
// as its one key.
func secretPaths(p podSpec) []string {
	var paths []string
	for _, v := range p.Volumes {
		if v.Projected == nil {
			continue
		}
		for _, s := range v.Projected.Sources {
			if s.Secret == nil {
				continue
			}
			for _, item := range s.Secret.Items {
				if item.Key == item.Path && s.Secret.Name == strings.ReplaceAll(item.Key, "_", "-") {
					paths = append(paths, item.Path)
				} else {
					paths = append(paths, "misnamed:"+s.Secret.Name+"/"+item.Key)
				}
			}
		}
	}
	slices.Sort(paths)
	return paths
}

// Several replicas of the api, the work role and web, each with a
// disruption budget, so a drained node never takes all of one.
func TestServingWorkloadsHaveReplicasAndABudget(t *testing.T) {
	t.Parallel()
	objects := render(t, "base")
	budgets := map[string]bool{}
	for _, b := range ofKind(objects, "PodDisruptionBudget") {
		budgets[b.Metadata.Name] = true
	}
	for _, d := range ofKind(objects, "Deployment") {
		if !slices.Contains([]string{"api", "work", "web"}, d.Metadata.Name) {
			continue
		}
		if d.Spec.Replicas == nil || *d.Spec.Replicas < 2 || !budgets[d.Metadata.Name] {
			t.Errorf("%s: replicas %v, budget %v; want two or more and a PodDisruptionBudget", d.Metadata.Name, d.Spec.Replicas, budgets[d.Metadata.Name])
		}
	}
}

// The smoke's kind node is pinned by digest and runs at least the
// Kubernetes version make k8s-lint checks the manifests against (1.36, the
// oldest with MutatingAdmissionPolicy GA), so a kind release cannot drop it
// below.
func TestKindNodeIsPinned(t *testing.T) {
	t.Parallel()
	config, err := os.ReadFile("overlays/dev/kind-config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	makefile, err := os.ReadFile("../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	least := regexp.MustCompile(`(?m)^K8S_VERSION := 1\.(\d+)\.`).FindSubmatch(makefile)
	nodes := regexp.MustCompile(`(?m)^\s+image: (\S+)$`).FindAllSubmatch(config, -1)
	if least == nil || len(nodes) == 0 {
		t.Fatal("no K8S_VERSION in the Makefile or no node image in kind-config.yaml")
	}
	leastMinor, _ := strconv.Atoi(string(least[1]))
	for _, n := range nodes {
		image := string(n[1])
		v := regexp.MustCompile(`^kindest/node:v1\.(\d+)\.\d+@`).FindStringSubmatch(image)
		if !pinnedImage.MatchString(image) || v == nil {
			t.Errorf("node image %s, want kindest/node:v1.N.M by digest", image)
			continue
		}
		if minor, _ := strconv.Atoi(v[1]); minor < leastMinor {
			t.Errorf("node image %s is older than K8S_VERSION 1.%s", image, least[1])
		}
	}
}

// checkGoMemoryLimit: a container of our Go roles or of web (Caddy) sets
// GOMEMLIMIT to 80 to 90% of its memory limit, as compose.yaml's services
// do, so its collector works harder before the kernel kills it.
func checkGoMemoryLimit(t *testing.T, c container) {
	t.Helper()
	mebibytes := func(text, unit string) int {
		n, err := strconv.Atoi(strings.TrimSuffix(text, unit))
		if err != nil || !strings.HasSuffix(text, unit) {
			return 0
		}
		return n
	}
	limit := mebibytes(c.Resources.Limits["memory"], "Mi")
	if gi := mebibytes(c.Resources.Limits["memory"], "Gi"); gi > 0 {
		limit = gi << 10
	}
	soft := mebibytes(env(c)["GOMEMLIMIT"], "MiB")
	if soft < limit*8/10 || soft > limit*9/10 {
		t.Errorf("%s: GOMEMLIMIT %q against the memory limit %q: want 80 to 90%% of it", c.Name, env(c)["GOMEMLIMIT"], c.Resources.Limits["memory"])
	}
}

// pgDumpToAge is pg_dump writing to its standard output, which age
// encrypts to the mounted recipients, in a shell that fails the pipe when
// pg_dump does.
var pgDumpToAge = regexp.MustCompile(`(?s)set -o pipefail.*pg_dump "\$DATABASE_URL" [^|;&>]*\| age --encrypt --recipients-file /run/backup-recipients/`)

// No build writes a database dump in plaintext, as backup.sh writes none
// on a Compose host: every pg_dump goes straight into age, to the age
// keys of the ConfigMap backup-recipients, and every pg_restore reads the
// dump deploy.sh decrypts on the operator's machine from its standard
// input, never a file of the volume.
func TestNoDumpIsPlaintext(t *testing.T) {
	t.Parallel()
	dumps := 0
	for _, b := range builds {
		for _, w := range workloads(t, b) {
			for _, c := range slices.Concat(w.pod.Containers, w.pod.InitContainers) {
				if checkDump(t, b+"/"+w.name, w.pod, strings.Join(c.Args, " ")) {
					dumps++
				}
			}
		}
	}
	if dumps == 0 {
		t.Error("no build takes a dump; the test reads nothing")
	}
}

// checkDump checks a container's script and says whether it dumps.
func checkDump(t *testing.T, name string, pod podSpec, script string) bool {
	t.Helper()
	if _, args, ok := strings.Cut(script, "pg_restore "); ok && strings.Contains(args, "/backups") {
		t.Errorf("%s: pg_restore reads a file of the volume: %s", name, script)
	}
	if !strings.Contains(script, "pg_dump") {
		return false
	}
	if !pgDumpToAge.MatchString(script) || strings.Contains(script, "--file") || !mountsRecipients(pod) {
		t.Errorf("%s: pg_dump does not write into age to the keys of backup-recipients:\n%s", name, script)
	}
	return true
}

// mountsRecipients: the pod's first container reads /run/backup-recipients
// from the ConfigMap backup-recipients, by the name kustomize gives it.
func mountsRecipients(pod podSpec) bool {
	for _, m := range pod.Containers[0].VolumeMounts {
		for _, v := range pod.Volumes {
			if m.MountPath == "/run/backup-recipients" && v.Name == m.Name && v.ConfigMap != nil && strings.HasPrefix(v.ConfigMap.Name, "backup-recipients") {
				return true
			}
		}
	}
	return false
}
