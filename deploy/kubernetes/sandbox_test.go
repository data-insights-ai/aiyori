// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package kubernetes_test

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// sandboxBuilds are the sandboxes' side as an operator applies it,
// deploy.sh's <overlay>/sandbox.
var sandboxBuilds = []string{"sandbox", "overlays/dev/sandbox", "overlays/production/sandbox", "overlays/instance/sandbox"}

// sandboxNamespaceList are the namespaces sandboxes run in, one per kind
// of server; the controller's is aiyori-sandbox-system.
var sandboxNamespaceList = []string{"aiyori-sandbox", "aiyori-sandbox-internet"}

// dockerProxyRules maps each rule docker-proxy enforces on a Compose host
// (internal/modules/assistant/internal/sandbox/docker) to what enforces
// it here: a text of the validating policy's expressions, or another
// mechanism this test checks below. ADR 0021 lists the same.
var dockerProxyRules = map[string]string{
	"Image: an allowed image by digest":                     "c.image in variables.images",
	"NetworkMode: the server's own network":                 "network policies of the namespace",
	"Runtime: runsc":                                        "object.spec.runtimeClassName == params.data.runtimeClassName",
	"SecurityOpt: no-new-privileges only":                   "!c.securityContext.allowPrivilegeEscalation",
	"PortBindings: loopback only":                           "p.hostPort == 0",
	"Privileged, CapAdd and every other HostConfig refused": "!has(c.securityContext.capabilities.add)",
	"Binds, Mounts, volumes refused":                        "has(v.emptyDir) && has(v.emptyDir.sizeLimit) && v.size() == 2",
	"NetworkMode host, PidMode, IpcMode refused":            "object.spec.hostNetwork",
	"MaskedPaths and ReadonlyPaths null only":               `c.securityContext.procMount != "Default"`,
	"Memory, NanoCpus within the capacity":                  "quantity(params.data.maxCPU)",
	"PidsLimit within the capacity":                         "the kubelet's podPidsLimit",
	"Two containers a server":                               "the namespace's ResourceQuota",
	"exec, other containers and calls refused":              "the Roles",
}

func TestTheAdmissionPolicyEnforcesDockerProxysRules(t *testing.T) {
	t.Parallel()
	objects := render(t, "sandbox")
	var expressions []string
	for _, p := range ofKind(objects, "ValidatingAdmissionPolicy") {
		for _, v := range p.Spec.Validations {
			expressions = append(expressions, v.Expression)
		}
	}
	all := strings.Join(expressions, "\n")
	for rule, text := range dockerProxyRules {
		if !strings.HasPrefix(text, "the ") && !strings.HasPrefix(text, "network ") && !strings.Contains(all, text) {
			t.Errorf("docker-proxy's %q: the policy has no %s", rule, text)
		}
	}
	policy := configMap(t, objects, "sandbox-policy")
	cpu, memory := maxResources(t)
	if want := composeEnv(t, "docker-proxy", "DOCKER_PROXY_IMAGES"); policy["images"] != want {
		t.Errorf("the allowed images %q, docker-proxy's %q", policy["images"], want)
	}
	if want := strconv.Itoa(cpu); policy["maxCPU"] != want {
		t.Errorf("maxCPU %q, want runs.MaxResources' %s", policy["maxCPU"], want)
	}
	if want := fmt.Sprintf("%dGi", memory); policy["maxMemory"] != want {
		t.Errorf("maxMemory %q, want runs.MaxResources' %s", policy["maxMemory"], want)
	}
	kind, err := os.ReadFile("overlays/dev/kind-config.yaml")
	if err != nil || !strings.Contains(string(kind), "podPidsLimit: 256") {
		t.Error("the kind cluster does not bound a pod's processes to docker-proxy's 256")
	}
}

// Every sandbox namespace enforces Pod Security restricted and both
// policies, has docker-proxy's capacity, and the production overlay runs
// sandboxes on a RuntimeClass.
func TestSandboxNamespacesAreBoundedAndRestricted(t *testing.T) {
	t.Parallel()
	objects := render(t, "sandbox")
	for _, n := range ofKind(objects, "Namespace") {
		if n.Metadata.Labels["pod-security.kubernetes.io/enforce"] != "restricted" {
			t.Errorf("%s: Pod Security is not enforced restricted", n.Metadata.Name)
		}
	}
	if got := len(ofKind(objects, "MutatingAdmissionPolicyBinding", "ValidatingAdmissionPolicyBinding")); got != 3 {
		t.Errorf("%d policy bindings, want the mutating one and the validating one twice, the namespace's and the floor", got)
	}
	cpu, memory := maxResources(t)
	for _, ns := range sandboxNamespaceList {
		q := inNamespace(ofKind(objects, "ResourceQuota"), ns)
		// Two servers per network, one sandbox each.
		if len(q) != 1 || q[0].Spec.Hard["pods"] != "2" || q[0].Spec.Hard["limits.cpu"] != strconv.Itoa(2*cpu) ||
			q[0].Spec.Hard["limits.memory"] != fmt.Sprintf("%dGi", 2*memory) {
			t.Errorf("%s: quota %+v, want two pods of runs.MaxResources", ns, q)
		}
		l := inNamespace(ofKind(objects, "LimitRange"), ns)
		if len(l) != 1 || l[0].Spec.Limits[0].Max["cpu"] != strconv.Itoa(cpu) || l[0].Spec.Limits[0].Max["memory"] != fmt.Sprintf("%dGi", memory) {
			t.Errorf("%s: limit range %+v, want one container at most runs.MaxResources", ns, l)
		}
	}
	if configMap(t, render(t, "overlays/production/sandbox"), "sandbox-policy")["runtimeClassName"] == "" {
		t.Error("the production overlay runs sandboxes without a RuntimeClass")
	}
}

// The grants: Roles in their namespaces only, the servers' alone on
// BatchSandboxes, none on Secrets, exec, attach or port forwards, no
// wildcard, and bound to exactly the accounts named.
func TestSandboxRolesAreNamespacedAndMinimal(t *testing.T) {
	t.Parallel()
	for _, b := range sandboxBuilds {
		objects := render(t, b)
		if cluster := ofKind(objects, "ClusterRole", "ClusterRoleBinding"); len(cluster) > 0 {
			t.Errorf("%s: cluster-wide grants %v", b, cluster)
		}
		// The instance's namespace: aiyori, or aiyori-<instance> on a
		// shared cluster, which prefixes its sandbox namespaces.
		app := "aiyori"
		for _, d := range ofKind(objects, "Deployment") {
			if d.Metadata.Name == "opensandbox-controller" {
				app = strings.TrimSuffix(d.Metadata.Namespace, "-sandbox-system")
			}
		}
		for _, r := range ofKind(objects, "Role") {
			checkRole(t, r, app)
		}
		for _, rb := range ofKind(objects, "RoleBinding") {
			want := map[string]string{"opensandbox-controller": app + "-sandbox-system/opensandbox-controller"}[rb.RoleRef.Name]
			if rb.RoleRef.Name == "opensandbox-server" {
				want = app + "/" + map[string]string{app + "-sandbox": "opensandbox", app + "-sandbox-internet": "opensandbox-internet"}[rb.Metadata.Namespace]
			}
			if len(rb.Subjects) != 1 || rb.Subjects[0].Kind != "ServiceAccount" || rb.Subjects[0].Namespace+"/"+rb.Subjects[0].Name != want {
				t.Errorf("%s/%s: subjects %+v, want %s", rb.Metadata.Namespace, rb.Metadata.Name, rb.Subjects, want)
			}
		}
	}
}

func checkRole(t *testing.T, r object, app string) {
	t.Helper()
	name := r.Metadata.Namespace + "/" + r.Metadata.Name
	if r.Metadata.Name == "opensandbox-server" {
		read := []string{"get", "list", "watch"}
		want := []policyRule{
			{APIGroups: []string{"sandbox.opensandbox.io"}, Resources: []string{"batchsandboxes"}, Verbs: []string{"create", "get", "list", "watch", "delete"}},
			{APIGroups: []string{""}, Resources: []string{"pods"}, Verbs: read},
			{APIGroups: []string{"sandbox.opensandbox.io"}, Resources: []string{"sandboxsnapshots"}, Verbs: read},
			{APIGroups: []string{"sandbox.fast.io"}, Resources: []string{"sandboxes", "sandboxsnapshots"}, Verbs: read},
		}
		if !slices.Contains([]string{app + "-sandbox", app + "-sandbox-internet"}, r.Metadata.Namespace) || fmt.Sprint(r.Rules) != fmt.Sprint(want) {
			t.Errorf("%s: %+v, want BatchSandboxes and reading pods and snapshots alone, in a sandbox namespace", name, r.Rules)
		}
	}
	for _, rule := range r.Rules {
		for _, res := range slices.Concat(rule.Resources, rule.Verbs, rule.APIGroups) {
			if res == "*" || res == "secrets" || res == "pods/exec" || res == "pods/attach" || res == "pods/portforward" ||
				res == "pods/ephemeralcontainers" || res == "escalate" || res == "bind" || res == "impersonate" {
				t.Errorf("%s: grants %s", name, res)
			}
		}
		if slices.Contains(rule.Resources, "pods") && slices.Contains(rule.Verbs, "create") && r.Metadata.Name != "opensandbox-controller" {
			t.Errorf("%s: creates pods; only the controller does", name)
		}
	}
}

// A sandbox is reached by its servers on execd's port alone and reaches
// nothing, or the proxy alone; the controller reaches the API server.
func TestSandboxNetworksMatchComposes(t *testing.T) {
	t.Parallel()
	policies := ofKind(render(t, "sandbox"), "NetworkPolicy")
	for _, ns := range append(sandboxNamespaceList, "aiyori-sandbox-system") {
		mine := inNamespace(policies, ns)
		if !slices.ContainsFunc(mine, func(p object) bool {
			return len(p.Spec.PodSelector.MatchLabels) == 0 && len(p.Spec.Ingress) == 0 && len(p.Spec.Egress) == 0 && len(p.Spec.PolicyTypes) == 2
		}) {
			t.Errorf("%s: no default deny of ingress and egress", ns)
		}
		for _, p := range mine {
			for _, r := range p.Spec.Ingress {
				kind := map[string]string{"aiyori-sandbox": "offline", "aiyori-sandbox-internet": "internet"}[ns]
				if len(r.From) != 1 || r.From[0].PodSelector == nil || r.From[0].PodSelector.MatchLabels["aiyori.io/sandbox-server"] != kind ||
					r.From[0].NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"] != "aiyori" || len(r.Ports) != 1 || r.Ports[0].Port != 44772 {
					t.Errorf("%s/%s: ingress %+v, want the %s servers on execd's port", ns, p.Metadata.Name, r, kind)
				}
			}
			for _, r := range p.Spec.Egress {
				checkSandboxEgress(t, ns, p, r)
			}
		}
	}
}

func checkSandboxEgress(t *testing.T, ns string, p object, r rule) {
	t.Helper()
	switch {
	case ns == "aiyori-sandbox-internet" && len(r.To) == 1 && r.To[0].PodSelector != nil &&
		r.To[0].PodSelector.MatchLabels["app.kubernetes.io/name"] == "sandbox-proxy" &&
		r.To[0].NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"] == "aiyori" && len(r.Ports) == 1 && r.Ports[0].Port == 3128:
	case ns == "aiyori-sandbox-system" && p.Spec.PodSelector.MatchLabels["app.kubernetes.io/name"] == "opensandbox-controller" &&
		len(r.To) == 1 && r.To[0].IPBlock != nil && len(r.Ports) == 1 && r.Ports[0].Port == 6443:
	default:
		t.Errorf("%s/%s: egress %+v; a sandbox reaches the proxy alone, the controller the API server", ns, p.Metadata.Name, r)
	}
}

// The controller runs as hardened as every other workload, with its own
// account's token.
func TestTheControllerIsHardened(t *testing.T) {
	t.Parallel()
	for _, b := range sandboxBuilds {
		for _, w := range workloads(t, b) {
			checkPod(t, w.name, w.pod)
			for _, c := range w.pod.Containers {
				checkContainer(t, b, c)
			}
		}
	}
}

// maxResources are runs.MaxResources, a container's most CPU (cores)
// and memory (GiB), as docker-proxy's DOCKER_PROXY_MAX_* default to them.
func maxResources(t *testing.T) (cores, gib int) {
	t.Helper()
	src, err := os.ReadFile("../../internal/modules/assistant/internal/runs/ports.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`MaxResources\s*= Resources\{CPUMillis: (\d+), MemoryMiB: (\d+)`).FindSubmatch(src)
	if m == nil {
		t.Fatal("runs.MaxResources not found")
	}
	millis, _ := strconv.Atoi(string(m[1]))
	mib, _ := strconv.Atoi(string(m[2]))
	return millis / 1000, mib / 1024
}

func inNamespace(objects []object, ns string) []object {
	return slices.DeleteFunc(slices.Clone(objects), func(o object) bool { return o.Metadata.Namespace != ns })
}

func configMap(t *testing.T, objects []object, name string) map[string]string {
	t.Helper()
	for _, c := range ofKind(objects, "ConfigMap") {
		if c.Metadata.Name == name {
			return c.Data
		}
	}
	t.Fatalf("no ConfigMap %s", name)
	return nil
}

func composeEnv(t *testing.T, service, name string) string {
	t.Helper()
	return compose(t).Services[service].Env(func(string) (string, bool) { return "", false })[name]
}

// The admission policies act on every namespace labeled
// aiyori.io/sandboxes and read their values there, so the policies are
// the cluster's while each instance on it allows its own images (ADR
// 0034): every such namespace holds sandbox-policy, and both sandbox
// namespaces of a build carry the label.
func TestEverySandboxNamespaceHoldsItsPolicyValues(t *testing.T) {
	t.Parallel()
	for _, b := range sandboxBuilds {
		objects := render(t, b)
		values := map[string]bool{}
		for _, c := range ofKind(objects, "ConfigMap") {
			if c.Metadata.Name == "sandbox-policy" {
				values[c.Metadata.Namespace] = true
			}
		}
		labeled := 0
		for _, ns := range ofKind(objects, "Namespace") {
			if ns.Metadata.Labels["aiyori.io/sandboxes"] == "" {
				continue
			}
			labeled++
			if !values[ns.Metadata.Name] {
				t.Errorf("%s: %s is under the admission policies but holds no sandbox-policy", b, ns.Metadata.Name)
			}
		}
		if labeled != len(sandboxNamespaceList) {
			t.Errorf("%s: %d namespaces labeled aiyori.io/sandboxes, want %d", b, labeled, len(sandboxNamespaceList))
		}
	}
}

// Whoever may write a sandbox namespace's sandbox-policy may narrow it,
// never lift it: a second binding holds every sandbox pod to the
// cluster's floor in the platform's namespace, the RuntimeClass and the
// capacity of runs.MaxResources, and production's floor names gVisor.
func TestTheClustersFloorHoldsEverySandboxNamespace(t *testing.T) {
	t.Parallel()
	objects := render(t, "sandbox")
	var floor bool
	for _, b := range ofKind(objects, "ValidatingAdmissionPolicyBinding") {
		floor = floor || b.Spec.PolicyName == "aiyori-sandbox-pods" && b.Spec.ParamRef.Name == "sandbox-floor" && b.Spec.ParamRef.Namespace == "aiyori-platform"
	}
	if !floor {
		t.Error("no binding holds the sandbox pods to the cluster's floor in aiyori-platform")
	}
	floorData := configMap(t, inNamespace(objects, "aiyori-platform"), "sandbox-floor")
	policy := configMap(t, inNamespace(objects, sandboxNamespaceList[0]), "sandbox-policy")
	if floorData["maxCPU"] != policy["maxCPU"] || floorData["maxMemory"] != policy["maxMemory"] || floorData["images"] != "" {
		t.Errorf("floor %v, want the capacity of sandbox-policy and no images", floorData)
	}
	if got := configMap(t, inNamespace(render(t, "overlays/production/sandbox"), "aiyori-platform"), "sandbox-floor")["runtimeClassName"]; got != "gvisor" {
		t.Errorf("production's floor RuntimeClass %q, want gvisor", got)
	}
}
