// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package kubernetes_test checks that the Kustomize builds of
// deploy/kubernetes keep compose.yaml's promises (ADR 0021): the hardening
// of hardening_test.go and parity with Compose, service by service: its
// networks, environment, secrets, images and certificates. It renders each
// build with the pinned kustomize and reads Compose with composefile.
package kubernetes_test

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/data-insights-ai/aiyori/deploy/compose/composefile"
)

// builds are the kustomizations an operator applies (the Makefile's
// K8S_BUILDS); base and audit-prune are parts, the overlays whole. A
// workload in several builds is compared with Compose as production's,
// the last (everyWorkload); instance_test.go checks what an instance
// changes.
var builds = []string{"base", "overlays/dev", "overlays/instance", "overlays/production", "overlays/instance/audit-prune", "audit-prune"}

// object is what the tests read of a rendered resource.
type object struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name      string            `yaml:"name"`
		Namespace string            `yaml:"namespace"`
		Labels    map[string]string `yaml:"labels"`
	} `yaml:"metadata"`
	Spec spec `yaml:"spec"`
	// ConfigMap
	Data map[string]string `yaml:"data"`
	// Role and RoleBinding
	Rules    []policyRule `yaml:"rules"`
	Subjects []struct {
		Kind      string `yaml:"kind"`
		Name      string `yaml:"name"`
		Namespace string `yaml:"namespace"`
	} `yaml:"subjects"`
	RoleRef struct {
		Kind string `yaml:"kind"`
		Name string `yaml:"name"`
	} `yaml:"roleRef"`
}

// policyRule is a Role's grant.
type policyRule struct {
	APIGroups     []string `yaml:"apiGroups"`
	Resources     []string `yaml:"resources"`
	ResourceNames []string `yaml:"resourceNames"`
	Verbs         []string `yaml:"verbs"`
}

// spec holds the fields of the kinds the tests read: workloads,
// certificates, Services, NetworkPolicies and ExternalSecrets.
type spec struct {
	Replicas *int `yaml:"replicas"`
	// Deployment
	Strategy struct {
		Type          string `yaml:"type"`
		RollingUpdate struct {
			MaxSurge string `yaml:"maxSurge"`
		} `yaml:"rollingUpdate"`
	} `yaml:"strategy"`
	Template struct {
		Metadata struct {
			Labels map[string]string `yaml:"labels"`
		} `yaml:"metadata"`
		Spec podSpec `yaml:"spec"`
	} `yaml:"template"`
	// Certificate
	CommonName  string   `yaml:"commonName"`
	DNSNames    []string `yaml:"dnsNames"`
	URIs        []string `yaml:"uris"`
	Usages      []string `yaml:"usages"`
	Duration    string   `yaml:"duration"`
	RenewBefore string   `yaml:"renewBefore"`
	SecretName  string   `yaml:"secretName"`
	IsCA        bool     `yaml:"isCA"`
	PrivateKey  struct {
		Algorithm string `yaml:"algorithm"`
		Size      int    `yaml:"size"`
	} `yaml:"privateKey"`
	IssuerRef struct {
		Name string `yaml:"name"`
		Kind string `yaml:"kind"`
	} `yaml:"issuerRef"`
	Subject struct {
		Organizations []string `yaml:"organizations"`
	} `yaml:"subject"`
	// Service
	ClusterIP                string `yaml:"clusterIP"`
	PublishNotReadyAddresses bool   `yaml:"publishNotReadyAddresses"`
	// ExternalSecret
	SecretStoreRef struct {
		Kind string `yaml:"kind"`
		Name string `yaml:"name"`
	} `yaml:"secretStoreRef"`
	// Admission policy bindings
	PolicyName string `yaml:"policyName"`
	ParamRef   struct {
		Name      string `yaml:"name"`
		Namespace string `yaml:"namespace"`
	} `yaml:"paramRef"`
	// ResourceQuota, LimitRange and admission policies
	Hard   map[string]string `yaml:"hard"`
	Limits []struct {
		Type string            `yaml:"type"`
		Max  map[string]string `yaml:"max"`
	} `yaml:"limits"`
	Validations []struct {
		Expression string `yaml:"expression"`
	} `yaml:"validations"`
	Mutations []struct {
		ApplyConfiguration struct {
			Expression string `yaml:"expression"`
		} `yaml:"applyConfiguration"`
	} `yaml:"mutations"`
	Selector map[string]any `yaml:"selector"` // a Service's labels, a workload's matchLabels
	// NetworkPolicy
	PodSelector selector `yaml:"podSelector"`
	PolicyTypes []string `yaml:"policyTypes"`
	Ingress     []rule   `yaml:"ingress"`
	Egress      []rule   `yaml:"egress"`
	// ExternalSecret
	Target struct {
		Name     string `yaml:"name"`
		Template struct {
			Data map[string]string `yaml:"data"`
		} `yaml:"template"`
	} `yaml:"target"`
	Data []struct {
		SecretKey string `yaml:"secretKey"`
		RemoteRef struct {
			Key string `yaml:"key"`
		} `yaml:"remoteRef"`
	} `yaml:"data"`
}

type podSpec struct {
	RestartPolicy                 string      `yaml:"restartPolicy"`
	AutomountServiceAccountToken  *bool       `yaml:"automountServiceAccountToken"`
	ServiceAccountName            string      `yaml:"serviceAccountName"`
	HostNetwork                   bool        `yaml:"hostNetwork"`
	HostPID                       bool        `yaml:"hostPID"`
	HostIPC                       bool        `yaml:"hostIPC"`
	SecurityContext               podSecurity `yaml:"securityContext"`
	Containers                    []container `yaml:"containers"`
	InitContainers                []container `yaml:"initContainers"`
	Volumes                       []volume    `yaml:"volumes"`
	TerminationGracePeriodSeconds *int        `yaml:"terminationGracePeriodSeconds"`
}

type podSecurity struct {
	RunAsNonRoot   *bool   `yaml:"runAsNonRoot"`
	RunAsUser      *int    `yaml:"runAsUser"`
	SeccompProfile seccomp `yaml:"seccompProfile"`
}

type seccomp struct {
	Type string `yaml:"type"`
}

type container struct {
	Name  string   `yaml:"name"`
	Image string   `yaml:"image"`
	Args  []string `yaml:"args"`
	Ports []struct {
		ContainerPort int    `yaml:"containerPort"`
		Protocol      string `yaml:"protocol"`
	} `yaml:"ports"`
	Env []struct {
		Name      string         `yaml:"name"`
		Value     *string        `yaml:"value"`
		ValueFrom map[string]any `yaml:"valueFrom"`
	} `yaml:"env"`
	EnvFrom      []any `yaml:"envFrom"`
	VolumeMounts []struct {
		Name      string `yaml:"name"`
		MountPath string `yaml:"mountPath"`
		ReadOnly  bool   `yaml:"readOnly"`
	} `yaml:"volumeMounts"`
	Resources struct {
		Requests map[string]string `yaml:"requests"`
		Limits   map[string]string `yaml:"limits"`
	} `yaml:"resources"`
	StartupProbe    *probe `yaml:"startupProbe"`
	ReadinessProbe  *probe `yaml:"readinessProbe"`
	LivenessProbe   *probe `yaml:"livenessProbe"`
	SecurityContext struct {
		AllowPrivilegeEscalation *bool   `yaml:"allowPrivilegeEscalation"`
		Privileged               *bool   `yaml:"privileged"`
		ReadOnlyRootFilesystem   *bool   `yaml:"readOnlyRootFilesystem"`
		RunAsNonRoot             *bool   `yaml:"runAsNonRoot"`
		SeccompProfile           seccomp `yaml:"seccompProfile"`
		Capabilities             struct {
			Drop []string `yaml:"drop"`
			Add  []string `yaml:"add"`
		} `yaml:"capabilities"`
	} `yaml:"securityContext"`
}

// probe is a container's probe; only exec probes are read.
type probe struct {
	Exec *struct {
		Command []string `yaml:"command"`
	} `yaml:"exec"`
}

// projection is a source of a projected volume.
type projection struct {
	Secret *struct {
		Name  string `yaml:"name"`
		Items []struct {
			Key  string `yaml:"key"`
			Path string `yaml:"path"`
		} `yaml:"items"`
	} `yaml:"secret"`
	ServiceAccountToken *struct {
		Path string `yaml:"path"`
	} `yaml:"serviceAccountToken"`
}

type volume struct {
	Name      string `yaml:"name"`
	ConfigMap *struct {
		Name string `yaml:"name"`
	} `yaml:"configMap"`
	Secret *struct {
		SecretName string `yaml:"secretName"`
	} `yaml:"secret"`
	Projected *struct {
		Sources []projection `yaml:"sources"`
	} `yaml:"projected"`
	EmptyDir *struct {
		Medium    string `yaml:"medium"`
		SizeLimit string `yaml:"sizeLimit"`
	} `yaml:"emptyDir"`
	PersistentVolumeClaim *struct {
		ClaimName string `yaml:"claimName"`
	} `yaml:"persistentVolumeClaim"`
	HostPath any `yaml:"hostPath"`
}

// workload is a Deployment, StatefulSet or Job: the Compose service of
// its name.
type workload struct {
	name   string
	labels map[string]string
	pod    podSpec
}

var rendered sync.Map // build → []object

// render is the build's resources, rendered once per test run.
func render(t *testing.T, build string) []object {
	t.Helper()
	if objects, ok := rendered.Load(build); ok {
		return objects.([]object)
	}
	visitInputs(t)
	cmd := exec.CommandContext(t.Context(), "go", "tool", "-modfile=../../tools/go.mod", "kustomize", "build",
		"--load-restrictor", "LoadRestrictionsNone", build)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("kustomize build %s: %v\n%s", build, err, stderr.String())
	}
	var objects []object
	decoder := yaml.NewDecoder(bytes.NewReader(out))
	for {
		var o object
		if err := decoder.Decode(&o); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("%s: %v", build, err)
		}
		objects = append(objects, o)
	}
	rendered.Store(build, objects)
	return objects
}

func ofKind(objects []object, kinds ...string) []object {
	var out []object
	for _, o := range objects {
		for _, k := range kinds {
			if o.Kind == k {
				out = append(out, o)
			}
		}
	}
	return out
}

func workloads(t *testing.T, build string) []workload {
	t.Helper()
	var out []workload
	for _, o := range ofKind(render(t, build), "Deployment", "StatefulSet", "DaemonSet", "Job") {
		out = append(out, workload{name: o.Metadata.Name, labels: o.Spec.Template.Metadata.Labels, pod: o.Spec.Template.Spec})
	}
	return out
}

// everyWorkload is each workload of every build by name: the same
// workload in two builds is one, the last build's.
func everyWorkload(t *testing.T) map[string]workload {
	t.Helper()
	out := map[string]workload{}
	for _, b := range builds {
		for _, w := range workloads(t, b) {
			out[w.name] = w
		}
	}
	return out
}

func compose(t *testing.T) composefile.File {
	t.Helper()
	f, err := composefile.Load("../compose/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// env is a container's environment: literal values as they are, a value
// from the settings ConfigMap as "settings:<key>", from another
// ConfigMap as "configmap:<name>/<key>" and any other as "elsewhere".
func env(c container) map[string]string {
	out := map[string]string{}
	for _, e := range c.Env {
		switch {
		case e.Value != nil:
			out[e.Name] = *e.Value
		case e.ValueFrom != nil:
			out[e.Name] = configKey(e.ValueFrom)
		default:
			out[e.Name] = ""
		}
	}
	return out
}

func configKey(from map[string]any) string {
	ref, _ := from["configMapKeyRef"].(map[string]any)
	key, _ := ref["key"].(string)
	name, _ := ref["name"].(string)
	switch {
	case ref == nil:
		return "elsewhere"
	case strings.HasPrefix(name, "settings-"):
		return "settings:" + key
	}
	return "configmap:" + name + "/" + key
}

// eachWorkload calls check with every workload of every build, named
// build/workload.
func eachWorkload(t *testing.T, check func(name string, w workload)) {
	t.Helper()
	for _, b := range builds {
		for _, w := range workloads(t, b) {
			check(b+"/"+w.name, w)
		}
	}
}

// visitInputs stats every file kustomize may read, here and in
// deploy/compose, so go test's cache, which sees only the files the test
// process itself opens, runs the tests again when one of them changes.
func visitInputs(t *testing.T) {
	t.Helper()
	for _, root := range []string{".", "../compose"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case d.IsDir() && d.Name() == ".state": // the secrets, which no build reads
				return filepath.SkipDir
			case d.IsDir():
				return nil
			}
			_, err = os.ReadFile(path)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
