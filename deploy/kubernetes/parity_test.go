// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package kubernetes_test

import (
	"cmp"
	"encoding/json/v2"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/data-insights-ai/aiyori/internal/app"
)

// composeOnly are the Compose services without a workload here, and why.
var composeOnly = map[string]string{
	"certs":        "cert-manager issues the certificates (certificates.yaml)",
	"certs-renew":  "cert-manager renews them",
	"docker-proxy": "the API server's admission policies and the Roles of ../sandbox (ADR 0021)",
}

// kubernetesOnly are the workloads without a Compose service, and why:
// Jobs of deploy.sh's sequence (ADR 0034) that a Compose host runs as
// commands of a service. They are hardened and networked like the rest.
var kubernetesOnly = map[string]string{
	"audit-verify": "deploy.sh checks the audit chain; Compose runs `compose run api audit-verify` (deploy.sh audit)",
	"first-admin":  "an instance invites its first admin; Compose runs `compose run api invite -once` (deploy.sh install)",
	"close-anonymous-polls": "the way back to a release before anonymous polls closes them; Compose runs " +
		"`compose run api close-anonymous-polls` (deploy.sh rollback)",
	"provision":     "an instance's database on a shared cluster; Compose has its own PostgreSQL and init.sql",
	"backup":        "the database's dump before an upgrade; Compose runs backup.sh",
	"restore-check": "the backup checked before a failed upgrade's reset; Compose's deploy.sh restorable",
	"restore":       "the dump back after a failed upgrade; Compose's deploy.sh rollback",
}

// The variables and secrets one side has and the other not, and why.
var (
	// A server's route to Docker, which is the Kubernetes API here.
	composeOnlyEnv = map[string][]string{
		"opensandbox-1": {"DOCKER_HOST"}, "opensandbox-2": {"DOCKER_HOST"},
		"opensandbox-internet-1": {"DOCKER_HOST"}, "opensandbox-internet-2": {"DOCKER_HOST"},
	}
	// A server listens on its pod's address, not a fixed one, and creates
	// sandboxes in its network's namespace, not on a Docker network
	// (start.sh puts both into server.toml).
	ownValues = []string{"SANDBOX_HOST", "SANDBOX_NETWORK"}
	// Attachments in a bucket, which every replica on any node shares, and
	// the api's spool of uploads without a length for it; the cut of
	// audit-prune from a ConfigMap instead of the command line.
	kubernetesOnlyEnv = map[string][]string{
		"api":         append(slices.Clone(s3Env), "STORAGE_SPOOL_DIR"),
		"work":        s3Env,
		"audit-prune": {"AUDIT_CUT"},
	}
	s3Env = []string{"STORAGE_S3_REGION", "STORAGE_S3_BUCKET", "STORAGE_S3_ENDPOINT", "STORAGE_S3_FORCE_PATH_STYLE",
		"STORAGE_S3_ACCESS_KEY_ID", "STORAGE_S3_SECRET_ACCESS_KEY_FILE"}
	composeOnlySecrets    = map[string][]string{}
	kubernetesOnlySecrets = map[string][]string{"api": {"storage_s3_secret_access_key"}, "work": {"storage_s3_secret_access_key"}}
)

// networks reads both forms Compose allows: a list of names or a map from
// name to settings.
func networks(node yaml.Node) []string {
	var names []string
	switch node.Kind {
	case yaml.SequenceNode:
		for _, n := range node.Content {
			names = append(names, n.Value)
		}
	case yaml.MappingNode:
		for i := 0; i < len(node.Content); i += 2 {
			names = append(names, node.Content[i].Value)
		}
	}
	slices.Sort(names)
	return names
}

func TestEveryComposeServiceRunsHere(t *testing.T) {
	t.Parallel()
	all := everyWorkload(t)
	for name := range compose(t).Services {
		if _, ok := all[name]; !ok && composeOnly[name] == "" {
			t.Errorf("%s: a Compose service without a workload; add one or say why in composeOnly", name)
		}
	}
}

// A stop waits as long as on Compose before it kills, and the work role's
// at least app.WorkStopGrace: its jobs' soft and hard stop and its hooks
// (internal/app/work.go).
func TestStopGraceMatchesCompose(t *testing.T) {
	t.Parallel()
	all := everyWorkload(t)
	for name, s := range compose(t).Services {
		w, ok := all[name]
		if !ok || s.StopGracePeriod == "" {
			continue
		}
		want, err := time.ParseDuration(s.StopGracePeriod)
		if err != nil {
			t.Fatal(name, err)
		}
		got := w.pod.TerminationGracePeriodSeconds
		if got == nil || time.Duration(*got)*time.Second != want {
			t.Errorf("%s: terminationGracePeriodSeconds %v, want Compose's %v", name, got, want)
		}
	}
	grace, err := time.ParseDuration(compose(t).Services["work"].StopGracePeriod)
	if err != nil || grace < app.WorkStopGrace {
		t.Errorf("work: stop_grace_period %v (%v), want at least the jobs' stops and the hooks, %v", grace, err, app.WorkStopGrace)
	}
}

// The same variables as Compose, the same fixed values, and each value the
// operator sets from the settings key of its name.
func TestEnvironmentMatchesCompose(t *testing.T) {
	t.Parallel()
	f := compose(t)
	for name, w := range everyWorkload(t) {
		if kubernetesOnly[w.name] != "" {
			continue
		}
		want := f.Services[name].Env(func(string) (string, bool) { return "", false })
		got := env(w.pod.Containers[0])
		for variable, value := range got {
			checkVariable(t, name, variable, value, f.Services[name].Environment[variable], want)
		}
		for variable := range want {
			if _, ok := got[variable]; !ok && !slices.Contains(composeOnlyEnv[name], variable) {
				t.Errorf("%s: compose's %s is missing", name, variable)
			}
		}
	}
}

// checkVariable checks one variable of the workload name against compose's
// environment want, whose raw value is compose's text.
func checkVariable(t *testing.T, name, variable, value string, raw any, want map[string]string) {
	t.Helper()
	if key, ok := strings.CutPrefix(value, "settings:"); ok && key != variable {
		t.Errorf("%s: %s comes from the setting %s", name, variable, key)
	}
	if strings.HasPrefix(value, "configmap:") && !slices.Contains(kubernetesOnlyEnv[name], variable) {
		t.Errorf("%s: %s comes from %s, not the settings", name, variable, value)
	}
	text, _ := raw.(string)
	if _, known := want[variable]; !known && !slices.Contains(kubernetesOnlyEnv[name], variable) {
		t.Errorf("%s: %s is not compose's; add it there or say why in kubernetesOnlyEnv", name, variable)
	} else if known && differsFromCompose(variable, value, text, want[variable]) {
		t.Errorf("%s: %s is %q, compose's %q", name, variable, value, want[variable])
	}
}

// differsFromCompose reports whether a fixed value differs from compose's
// fixed one; an interpolated compose value, a setting and a value
// Kubernetes sets itself (ownValues) are not compared.
func differsFromCompose(variable, value, composeText, composeValue string) bool {
	return !strings.Contains(composeText, "${") && !strings.HasPrefix(value, "settings:") &&
		value != composeValue && !slices.Contains(ownValues, variable)
}

func TestSecretsMatchCompose(t *testing.T) {
	t.Parallel()
	f := compose(t)
	for name, w := range everyWorkload(t) {
		if kubernetesOnly[w.name] != "" {
			continue
		}
		var want []string
		for _, s := range f.Services[name].Secrets {
			if !slices.Contains(composeOnlySecrets[name], s) {
				want = append(want, s)
			}
		}
		want = append(want, kubernetesOnlySecrets[name]...)
		slices.Sort(want)
		if got := secretPaths(w.pod); !slices.Equal(got, want) {
			t.Errorf("%s: secrets %v, want %v", name, got, want)
		}
	}
}

// ownImage of Compose is an image this repository builds, named by a
// variable with its development default.
var composeOwnImage = regexp.MustCompile(`^\$\{AIYORI_\w+:-([a-z-]+):dev\}$`)

// Every image is compose's: the same digest of another's image, the same
// repository of our own.
func TestImagesMatchCompose(t *testing.T) {
	t.Parallel()
	f := compose(t)
	eachWorkload(t, func(name string, w workload) {
		if kubernetesOnly[w.name] != "" {
			return
		}
		image := f.Services[w.name].Image
		got := w.pod.Containers[0].Image
		if own := composeOwnImage.FindStringSubmatch(image); own != nil {
			if repository(got) != own[1] {
				t.Errorf("%s: image %s, want the repository %s", name, got, own[1])
			}
		} else if got != image {
			t.Errorf("%s: image %s, compose's %s", name, got, image)
		}
	})
}

func repository(image string) string {
	image, _, _ = strings.Cut(image, "@")
	if i := strings.LastIndex(image, ":"); i > strings.LastIndex(image, "/") {
		image = image[:i]
	}
	return path.Base(image)
}

// Writable are compose's writable volumes, by name, and its tmpfs as
// memory-backed emptyDirs at the same paths, and the S3 spool, which
// Compose (attachments on disk) has no use for: a disk-backed emptyDir at
// STORAGE_SPOOL_DIR with a size limit. Every other mount is read-only.
func TestOnlyComposesWritableMountsAreWritable(t *testing.T) {
	t.Parallel()
	f := compose(t)
	eachWorkload(t, func(name string, w workload) {
		if kubernetesOnly[w.name] != "" {
			return
		}
		s := f.Services[w.name]
		var writable, tmpfs []string
		for _, v := range s.Volumes {
			if source, _, _ := strings.Cut(v, ":"); !strings.HasSuffix(v, ":ro") {
				writable = append(writable, source)
			}
		}
		for _, m := range w.pod.Containers[0].VolumeMounts {
			if m.ReadOnly {
				continue
			}
			i := slices.IndexFunc(w.pod.Volumes, func(v volume) bool { return v.Name == m.Name })
			switch {
			case i >= 0 && w.pod.Volumes[i].EmptyDir != nil && w.pod.Volumes[i].EmptyDir.Medium == "Memory":
				tmpfs = append(tmpfs, m.MountPath)
			case i >= 0 && spool(w.pod.Containers[0], w.pod.Volumes[i], m.MountPath):
			case !slices.Contains(writable, m.Name):
				t.Errorf("%s: %s is writable; compose writes %v", name, m.Name, writable)
			}
		}
		slices.Sort(tmpfs)
		if want := slices.Sorted(slices.Values(s.Tmpfs)); !slices.Equal(tmpfs, want) {
			t.Errorf("%s: memory volumes at %v, compose's tmpfs %v", name, tmpfs, want)
		}
	})
}

// Each workload mounts the certificate compose gives it at /run/certs.
func TestEveryWorkloadMountsComposesCertificate(t *testing.T) {
	t.Parallel()
	f := compose(t)
	eachWorkload(t, func(name string, w workload) {
		if kubernetesOnly[w.name] != "" {
			return
		}
		var want, got string
		for _, v := range f.Services[w.name].Volumes {
			if source, ok := strings.CutSuffix(v, ":/run/certs:ro"); ok {
				want = source
			}
		}
		for _, m := range w.pod.Containers[0].VolumeMounts {
			i := slices.IndexFunc(w.pod.Volumes, func(v volume) bool { return v.Name == m.Name })
			if m.MountPath == "/run/certs" && m.ReadOnly && i >= 0 && w.pod.Volumes[i].Secret != nil {
				got = w.pod.Volumes[i].Secret.SecretName
			}
		}
		if got != want {
			t.Errorf("%s: certificate %q at /run/certs, compose's %q", name, got, want)
		}
	})
}

// cert-manager issues exactly the certificates of certs.json, as the certs
// role does (internal/pki): ECDSA P-256, the workload as common name and
// SPIFFE ID, its DNS names, server use only with them, 30 days renewed 10
// days before, from the internal CA. Each DNS name is a Service's.
func TestCertificatesMatchCertsJSON(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../compose/certs.json")
	if err != nil {
		t.Fatal(err)
	}
	var plan struct {
		TrustDomain string `json:"trustDomain"`
		Workloads   []struct {
			Name string   `json:"name"`
			DNS  []string `json:"dns"`
		} `json:"workloads"`
	}
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatal(err)
	}
	objects := render(t, "base")
	certificates := map[string]spec{}
	for _, c := range ofKind(objects, "Certificate") {
		if !c.Spec.IsCA {
			certificates[c.Metadata.Name] = c.Spec
		}
	}
	for _, w := range plan.Workloads {
		c, ok := certificates["certs-"+w.Name]
		delete(certificates, "certs-"+w.Name)
		usages := []string{"digital signature", "client auth"}
		if len(w.DNS) > 0 {
			usages = append(usages, "server auth")
		}
		if !ok || c.SecretName != "certs-"+w.Name || c.CommonName != w.Name || !slices.Equal(c.DNSNames, w.DNS) ||
			!slices.Equal(c.URIs, []string{"spiffe://" + plan.TrustDomain + "/" + w.Name}) || !slices.Equal(c.Usages, usages) ||
			c.Duration != "720h" || c.RenewBefore != "240h" || c.PrivateKey.Algorithm != "ECDSA" || c.PrivateKey.Size != 256 ||
			c.IssuerRef.Name != "internal-ca" {
			t.Errorf("%s: certificate %+v does not match certs.json", w.Name, c)
		}
		for _, dns := range w.DNS {
			if !hasService(t, dns) {
				t.Errorf("%s: no Service answers for its name %s", w.Name, dns)
			}
		}
	}
	for name := range certificates {
		t.Errorf("%s: a certificate certs.json does not have", name)
	}
}

func hasService(t *testing.T, name string) bool {
	t.Helper()
	for _, b := range builds {
		for _, s := range ofKind(render(t, b), "Service") {
			if s.Metadata.Name == name {
				return true
			}
		}
	}
	return false
}

// promTarget is a scrape job of Prometheus or its Alertmanager.
type promTarget struct {
	JobName   string `yaml:"job_name"`
	Scheme    string `yaml:"scheme"`
	TLSConfig struct {
		CAFile     string `yaml:"ca_file"`
		CertFile   string `yaml:"cert_file"`
		KeyFile    string `yaml:"key_file"`
		ServerName string `yaml:"server_name"`
		Insecure   bool   `yaml:"insecure_skip_verify"`
	} `yaml:"tls_config"`
	DNSSD []struct {
		Names []string `yaml:"names"`
	} `yaml:"dns_sd_configs"`
}

// Prometheus scrapes every replica of the api, the work role and
// node-exporter and the single exporters, and calls Alertmanager, over
// mutual TLS with the monitor certificate, each verified under its own
// name; a replicated one through a headless Service of its pods.
func TestPrometheusScrapesEveryReplicaOverMutualTLS(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("base/prometheus/prometheus.yml")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		ScrapeConfigs []promTarget `yaml:"scrape_configs"`
		Alerting      struct {
			Alertmanagers []promTarget `yaml:"alertmanagers"`
		} `yaml:"alerting"`
	}
	if err := yaml.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	for i := range config.Alerting.Alertmanagers {
		config.Alerting.Alertmanagers[i].JobName = "alertmanager"
	}
	services := map[string]spec{}
	for _, s := range ofKind(render(t, "base"), "Service") {
		services[s.Metadata.Name] = s.Spec
	}
	var jobs []string
	for _, s := range slices.Concat(config.ScrapeConfigs, config.Alerting.Alertmanagers) {
		jobs = append(jobs, s.JobName)
		c := s.TLSConfig
		if s.Scheme != "https" || c.Insecure || c.CAFile != "/run/certs/ca.crt" || c.CertFile != "/run/certs/tls.crt" ||
			c.KeyFile != "/run/certs/tls.key" || c.ServerName != s.JobName {
			t.Errorf("%s: not mutual TLS with the monitor certificate under its own name: %+v", s.JobName, s)
		}
		for _, sd := range s.DNSSD {
			for _, name := range sd.Names {
				if svc := services[name]; svc.ClusterIP != "None" || svc.Selector["app.kubernetes.io/name"] != s.JobName {
					t.Errorf("%s: %s is no headless Service of its pods", s.JobName, name)
				}
			}
		}
	}
	// Alertmanager twice: scraped, and sent the alerts.
	want := []string{"alertmanager", "alertmanager", "api", "audit-verify", "blackbox-exporter", "node-exporter", "postgres-exporter", "redis-exporter", "work"}
	if slices.Sort(jobs); !slices.Equal(jobs, want) {
		t.Errorf("Prometheus scrapes %v, want %v", jobs, want)
	}
}

// spool reports the S3 spool: a disk-backed emptyDir with a size limit at
// the container's STORAGE_SPOOL_DIR.
func spool(c container, v volume, mountPath string) bool {
	return v.EmptyDir != nil && v.EmptyDir.Medium == "" && v.EmptyDir.SizeLimit != "" && env(c)["STORAGE_SPOOL_DIR"] == mountPath
}

// The api and the work role start and take traffic when ready, which needs
// PostgreSQL and Redis (aiyori health), and are restarted only when the
// process stops answering (aiyori health --live): an outage of the
// database takes every replica out of service, and none is restarted for
// it (OPERATIONS.md, Kubernetes).
func TestProbesAskReadinessAndLivenessOnlyTheProcess(t *testing.T) {
	t.Parallel()
	all := everyWorkload(t)
	ready, live := []string{"/aiyori", "health"}, []string{"/aiyori", "health", "--live"}
	for _, name := range []string{"api", "work"} {
		w, ok := all[name]
		if !ok {
			t.Fatalf("no workload %s", name)
		}
		c := w.pod.Containers[0]
		for kind, p := range map[string]*probe{"startup": c.StartupProbe, "readiness": c.ReadinessProbe} {
			if p == nil || p.Exec == nil || !slices.Equal(p.Exec.Command, ready) {
				t.Errorf("%s: the %s probe %+v, want %v", name, kind, p, ready)
			}
		}
		if p := c.LivenessProbe; p == nil || p.Exec == nil || !slices.Equal(p.Exec.Command, live) {
			t.Errorf("%s: the liveness probe %+v, want %v", name, p, live)
		}
	}
}

// The servers start execd as Compose's do: server.toml's [runtime] is
// Compose's but for its type, so the sandbox tests, which run on Compose,
// hold for the cluster's sandboxes too.
func TestOpenSandboxRuntimeMatchesCompose(t *testing.T) {
	t.Parallel()
	got := runtimeSettings(t, "base/opensandbox/server.toml")
	want := runtimeSettings(t, "../compose/opensandbox/server.toml")
	if len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("server.toml [runtime]: %q, compose's %q", got, want)
	}
}

// OpenSandbox releases its server, execd and controller together and tests
// no mix of them, but Dependabot sees only the server's image: every other
// copy, the CRDs included, moves with it by hand.
func TestOpenSandboxIsOneRelease(t *testing.T) {
	t.Parallel()
	named := regexp.MustCompile(`(?:opensandbox/[a-z]+:|OpenSandbox )release-([0-9.]+)`)
	server := named.FindStringSubmatch(compose(t).Services["opensandbox-1"].Image)
	if server == nil {
		t.Fatal("compose names no OpenSandbox release")
	}
	copies := 0
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() && d.Name() == ".state" {
			return cmp.Or(err, fs.SkipDir)
		}
		if ext := filepath.Ext(p); d.IsDir() || ext != ".yaml" && ext != ".toml" {
			return nil
		}
		raw, err := os.ReadFile(p)
		for _, m := range named.FindAllStringSubmatch(string(raw), -1) {
			if copies++; m[1] != server[1] {
				t.Errorf("%s: %s, but the server is release-%s", p, m[0], server[1])
			}
		}
		return err
	})
	if err != nil || copies < 10 {
		t.Errorf("%d images and CRDs of OpenSandbox read, %v", copies, err)
	}
}

// The Job close-anonymous-polls derives each poll's voters from the keys
// of their votes, so it reads SECRETS_KEK and its older keys as the api,
// whose command Compose runs, does.
func TestClosingAnonymousPollsReadsTheSecretsKEK(t *testing.T) {
	t.Parallel()
	w := everyWorkload(t)["close-anonymous-polls"]
	if len(w.pod.Containers) == 0 {
		t.Fatal("no Job close-anonymous-polls")
	}
	got, mounted := env(w.pod.Containers[0]), secretPaths(w.pod)
	for variable, file := range map[string]string{"SECRETS_KEK_FILE": "secrets_kek", "SECRETS_KEKS_OLDER_FILE": "secrets_keks_older"} {
		if got[variable] != "/run/secrets/"+file || !slices.Contains(mounted, file) {
			t.Errorf("%s is %q with %v mounted; want /run/secrets/%s", variable, got[variable], mounted, file)
		}
	}
}

// runtimeSettings are the lines of a server.toml's [runtime] other than
// its type, without comments.
func runtimeSettings(t *testing.T, name string) []string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var settings []string
	inRuntime := false
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "["):
			inRuntime = line == "[runtime]"
		case inRuntime && line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "type "):
			settings = append(settings, line)
		}
	}
	return settings
}
