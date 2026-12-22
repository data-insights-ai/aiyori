// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package kubernetes_test

import (
	"cmp"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

// The example instance on a shared platform (ADR 0034, overlays/instance).
const (
	instanceName      = "example"
	instanceNamespace = "aiyori-example"
)

// instanceNamespaces are the namespaces the instance may name: its own,
// its sandboxes' and the cluster's DNS.
var instanceNamespaces = []string{instanceNamespace, instanceNamespace + "-sandbox", instanceNamespace + "-sandbox-internet",
	instanceNamespace + "-sandbox-system", "kube-system"}

// An instance names nothing outside its namespaces and creates no object
// of the whole cluster but its namespaces: another instance's, and the
// cluster's sandbox CRDs and admission policies, are not its to change.
func TestAnInstanceStaysInItsNamespaces(t *testing.T) {
	t.Parallel()
	own := instanceNamespaces[:4]
	for _, b := range []string{"overlays/instance", "overlays/instance/sandbox", "overlays/instance/audit-prune"} {
		for _, o := range render(t, b) {
			name := b + ": " + o.Kind + " " + o.Metadata.Namespace + "/" + o.Metadata.Name
			checkOwnNamespace(t, name, o, own)
			for _, ns := range namedNamespaces(o) {
				if !slices.Contains(instanceNamespaces, ns) {
					t.Errorf("%s: names namespace %q", name, ns)
				}
			}
		}
	}
}

// checkOwnNamespace: the object is one of the instance's namespaces own,
// or in one, and binds only accounts of them.
func checkOwnNamespace(t *testing.T, name string, o object, own []string) {
	t.Helper()
	if o.Kind == "Namespace" && !slices.Contains(own, o.Metadata.Name) ||
		o.Kind != "Namespace" && !slices.Contains(own, o.Metadata.Namespace) {
		t.Errorf("%s: outside the instance's namespaces", name)
	}
	for _, s := range o.Subjects {
		if !slices.Contains(own, s.Namespace) {
			t.Errorf("%s: binds %s/%s", name, s.Namespace, s.Name)
		}
	}
}

// namedNamespaces are the namespaces the object's network policy rules
// and its pods' sandbox network name.
func namedNamespaces(o object) []string {
	var out []string
	for _, r := range slices.Concat(o.Spec.Ingress, o.Spec.Egress) {
		for _, p := range slices.Concat(r.From, r.To) {
			// The platform's Prometheus scrapes the instance: an ingress peer
			// alone, which TestThePlatformsMonitoringIsTheOnlyWayIn checks.
			if p.NamespaceSelector != nil && (!slices.Contains(r.From, p) || !isPlatformMonitor(p)) {
				out = append(out, p.NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"])
			}
		}
	}
	for _, c := range slices.Concat(o.Spec.Template.Spec.Containers, o.Spec.Template.Spec.InitContainers) {
		if v := env(c)["SANDBOX_NETWORK"]; v != "" {
			out = append(out, v)
		}
	}
	return out
}

// instanceDSN is every connection string of the example instance: its
// database, its logins, the cluster's CA.
var instanceDSN = regexp.MustCompile(`^host=postgres dbname=` + instanceName + ` user=` + instanceName +
	`_(app|work|migrate|audit_retention) sslmode=verify-full sslrootcert=/run/db-ca/ca\.crt` +
	`( sslcert=/run/db-certs/tls\.crt sslkey=/run/db-certs/tls\.key)?$`)

// Every connection of the instance to the shared cluster names its own
// database and logins and trusts the cluster's CA, which the pod mounts.
func TestAnInstanceReachesOnlyItsDatabase(t *testing.T) {
	t.Parallel()
	seen := 0
	for _, w := range instanceWorkloads(t) {
		for _, c := range slices.Concat(w.pod.Containers, w.pod.InitContainers) {
			seen += checkInstanceDSN(t, w.name, c)
		}
	}
	if seen < 9 {
		t.Errorf("%d connection strings, want those of api, work, six Jobs and audit-prune", seen)
	}
}

// checkInstanceDSN checks the container's connection strings and returns
// how many it has.
func checkInstanceDSN(t *testing.T, workload string, c container) int {
	t.Helper()
	mounted := false
	for _, m := range c.VolumeMounts {
		mounted = mounted || m.MountPath == "/run/db-ca"
	}
	n := 0
	for _, variable := range []string{"DATABASE_URL", "DATA_SOURCE_NAME"} {
		value, ok := env(c)[variable]
		if !ok {
			continue
		}
		n++
		if !instanceDSN.MatchString(value) {
			t.Errorf("%s/%s: %s is %q", workload, c.Name, variable, value)
		}
		if !mounted {
			t.Errorf("%s/%s: does not mount the cluster's CA", workload, c.Name)
		}
	}
	return n
}

// instanceWorkloads are the instance's workloads: its overlay's and its
// audit-prune's.
func instanceWorkloads(t *testing.T) []workload {
	t.Helper()
	return slices.Concat(workloads(t, "overlays/instance"), workloads(t, "overlays/instance/audit-prune"))
}

// databaseIssuer is the platform's ClusterIssuer of database client
// certificates, the only CA the shared cluster trusts for its clients.
const databaseIssuer = "aiyori-db"

// databaseLogins are the common names an instance's database
// certificates carry, by the login of the connection string.
var databaseLogins = map[string]string{"app": "api", "work": "work", "migrate": "migrate", "audit_retention": "audit-retention"}

// No connection of an instance to the shared cluster presents a
// certificate of a CA the instance's namespace holds: each presents one
// of the platform's ClusterIssuer, for its own organization and its
// login's name, so neither a leaked instance CA nor the overlay can make
// the cluster accept another instance's identity (ADR 0034).
func TestAnInstanceLogsInOnlyWithThePlatformsCertificates(t *testing.T) {
	t.Parallel()
	objects := render(t, "overlays/instance")
	issued := map[string]object{}
	for _, c := range ofKind(objects, "Certificate") {
		issued[c.Spec.SecretName] = c
	}
	for _, w := range instanceWorkloads(t) {
		for _, c := range slices.Concat(w.pod.Containers, w.pod.InitContainers) {
			checkDatabaseCertificate(t, w, c, issued)
		}
	}
}

// checkDatabaseCertificate checks the certificate the container presents
// to the database, if it connects: the file DATABASE_TLS_CERT or sslcert
// names, from a Secret the pod mounts that the platform's issuer signs.
func checkDatabaseCertificate(t *testing.T, w workload, c container, issued map[string]object) {
	t.Helper()
	dsn := cmp.Or(env(c)["DATABASE_URL"], env(c)["DATA_SOURCE_NAME"])
	if dsn == "" {
		return
	}
	name := w.name + "/" + c.Name
	fields := map[string]string{}
	for field := range strings.FieldsSeq(dsn) {
		k, v, _ := strings.Cut(field, "=")
		fields[k] = v
	}
	path := cmp.Or(env(c)["DATABASE_TLS_CERT"], fields["sslcert"])
	secret := ""
	for _, m := range c.VolumeMounts {
		if path != "" && filepath.Dir(path) == m.MountPath {
			secret = secretOf(w.pod, m.Name)
		}
	}
	cert, ok := issued[secret]
	login := strings.TrimPrefix(fields["user"], instanceName+"_")
	switch {
	case !ok:
		t.Errorf("%s: presents %q, not a certificate of the platform's issuer", name, path)
	case cert.Spec.IssuerRef.Kind != "ClusterIssuer" || cert.Spec.IssuerRef.Name != databaseIssuer:
		t.Errorf("%s: presents %s of %s %s, want ClusterIssuer %s", name, secret, cert.Spec.IssuerRef.Kind, cert.Spec.IssuerRef.Name, databaseIssuer)
	case !slices.Equal(cert.Spec.Subject.Organizations, []string{instanceName}) || cert.Spec.CommonName != databaseLogins[login]:
		t.Errorf("%s: logs in as %s with CN=%s,O=%v, want CN=%s,O=%s", name, login, cert.Spec.CommonName,
			cert.Spec.Subject.Organizations, databaseLogins[login], instanceName)
	}
}

// secretOf is the Secret the pod's volume name holds.
func secretOf(pod podSpec, name string) string {
	for _, v := range pod.Volumes {
		if v.Name == name && v.Secret != nil {
			return v.Secret.SecretName
		}
	}
	return ""
}

// The instance's Redis ACL, made from the passwords in its store, has
// the users deploy/compose/secrets.sh writes, with the same rights.
func TestAnInstancesRedisACLIsComposes(t *testing.T) {
	t.Parallel()
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	hash := regexp.MustCompile(`#(\$\(hash \w+\)|\{\{ \.\w+ \| sha256sum \}\})`)
	users := func(text string) []string {
		var out []string
		for line := range strings.Lines(text) {
			if line = strings.TrimSpace(line); strings.HasPrefix(line, "user ") {
				out = append(out, hash.ReplaceAllString(line, "#<hash>"))
			}
		}
		return out
	}
	compose := users(read("../compose/secrets.sh"))
	instance := users(read("components/instance/externalsecrets.yaml"))
	if len(compose) == 0 || !slices.Equal(compose, instance) {
		t.Errorf("the instance's ACL\n%s\nwant secrets.sh's\n%s", strings.Join(instance, "\n"), strings.Join(compose, "\n"))
	}
}

// identLine is a line of the cluster's pg_ident.conf in OPERATIONS: the
// map aiyori, the subject's quoted regular expression, the login.
var identLine = regexp.MustCompile(`^   aiyori (\S+) (\S+)$`)

// The cluster's pg_ident.conf in OPERATIONS maps the subject of each of
// the instance's database certificates, as cert-manager encodes it and
// PostgreSQL prints it (RFC 2253, common name first), to the login its
// connection names, and to no other. Each regular expression is quoted,
// as its comma would otherwise split the field.
func TestTheClustersIdentMapMatchesTheCertificates(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("../OPERATIONS.md")
	if err != nil {
		t.Fatal(err)
	}
	type mapping struct {
		subject *regexp.Regexp
		login   string
	}
	var maps []mapping
	for line := range strings.Lines(string(text)) {
		m := identLine.FindStringSubmatch(strings.TrimRight(line, "\n"))
		if m == nil {
			continue
		}
		pattern, quoted := strings.CutPrefix(m[1], `"/`)
		pattern, closed := strings.CutSuffix(pattern, `"`)
		if !quoted || !closed {
			t.Errorf("pg_ident.conf: %s is not a quoted regular expression", m[1])
			continue
		}
		maps = append(maps, mapping{regexp.MustCompile(pattern), m[2]})
	}
	certs := ofKind(render(t, "overlays/instance"), "Certificate")
	for login, cn := range databaseLogins {
		subject := certificateSubject(t, certs, cn)
		var got []string
		for _, m := range maps {
			if m.subject.MatchString(subject) {
				got = append(got, m.subject.ReplaceAllString(subject, strings.ReplaceAll(m.login, `\1`, "${1}")))
			}
		}
		if want := instanceName + "_" + login; !slices.Equal(got, []string{want}) {
			t.Errorf("%s maps to %v, want %s", subject, got, want)
		}
	}
}

// certificateSubject is the subject of the instance's database
// certificate for cn as PostgreSQL prints it: encoded by Go's x509, which
// cert-manager uses, from the Certificate's commonName and organizations.
func certificateSubject(t *testing.T, certs []object, cn string) string {
	t.Helper()
	for _, c := range certs {
		if c.Spec.IssuerRef.Name != databaseIssuer || c.Spec.CommonName != cn {
			continue
		}
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		name := pkix.Name{CommonName: c.Spec.CommonName, Organization: c.Spec.Subject.Organizations}
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: name, NotAfter: time.Now().Add(time.Hour)}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		return parsed.Subject.String()
	}
	t.Fatalf("no database certificate for %s", cn)
	return ""
}

// adminSecret is the Secret of the cluster administrator's connection
// string (CREATEDB, CREATEROLE over every instance).
const adminSecret = "admin-database-url"

// The cluster administrator's credential is never rendered into an
// instance's namespaces: no Secret or ExternalSecret of it, no key of it
// in the instance's store, no pod that mounts or names it. Only the
// instance's platform/ build holds Jobs that use it, all in the
// platform's namespace and labeled with the instance.
func TestTheClusterAdministratorStaysOutOfTheInstance(t *testing.T) {
	t.Parallel()
	for _, b := range []string{"overlays/instance", "overlays/instance/sandbox", "overlays/instance/audit-prune"} {
		for _, o := range render(t, b) {
			checkNoAdministrator(t, b+": "+o.Kind+" "+o.Metadata.Name, o)
		}
	}
	jobs := 0
	for _, o := range render(t, "overlays/instance/platform") {
		if o.Kind != "Job" || o.Metadata.Namespace != "aiyori-platform" || o.Metadata.Labels["aiyori.io/instance"] != instanceName {
			t.Errorf("platform: %s %s/%s, want only the instance's Jobs in aiyori-platform", o.Kind, o.Metadata.Namespace, o.Metadata.Name)
		}
		jobs++
	}
	if jobs != 2 {
		t.Errorf("platform: %d Jobs, want provision and reset", jobs)
	}
}

// checkNoAdministrator: the object is not, reads not, names not and
// mounts not the administrator's credential.
func checkNoAdministrator(t *testing.T, name string, o object) {
	t.Helper()
	if o.Metadata.Name == adminSecret {
		t.Errorf("%s: the administrator's credential", name)
	}
	for _, d := range o.Spec.Data {
		if strings.Contains(d.RemoteRef.Key, "admin_database_url") {
			t.Errorf("%s: reads %s", name, d.RemoteRef.Key)
		}
	}
	for _, c := range slices.Concat(o.Spec.Template.Spec.Containers, o.Spec.Template.Spec.InitContainers) {
		for variable := range env(c) {
			if strings.HasPrefix(variable, "ADMIN_DATABASE_URL") {
				t.Errorf("%s: names %s", name, variable)
			}
		}
	}
	if slices.Contains(secretsOf(o.Spec.Template.Spec), adminSecret) {
		t.Errorf("%s: mounts %s", name, adminSecret)
	}
}

// secretsOf are the Secrets the pod mounts, directly or projected.
func secretsOf(pod podSpec) []string {
	var out []string
	for _, v := range pod.Volumes {
		if v.Secret != nil {
			out = append(out, v.Secret.SecretName)
		}
		if v.Projected != nil {
			for _, p := range v.Projected.Sources {
				if p.Secret != nil {
					out = append(out, p.Secret.Name)
				}
			}
		}
	}
	return out
}

// The platform's monitoring is the only one of an instance (ADR 0034): it
// runs no Prometheus, Alertmanager or exporter but its Redis's, and each
// endpoint the platform's Prometheus scrapes admits only certificates of
// the platform's monitoring CA (the ConfigMap monitoring-ca) for it. That
// the network admits only that Prometheus, and the instance reaches
// nothing of it, the network tests check (isPlatformMonitor).
func TestThePlatformsMonitoringIsTheOnlyWayIn(t *testing.T) {
	t.Parallel()
	for _, w := range workloads(t, "overlays/instance") {
		switch {
		case slices.Contains([]string{"prometheus", "alertmanager", "postgres-exporter", "node-exporter", "blackbox-exporter"}, w.name):
			t.Errorf("%s: the instance's own monitoring", w.name)
		case w.name == "api" || w.name == "work":
			if path := env(w.pod.Containers[0])["MONITOR_CA_CERT"]; !mountsConfigMap(w.pod, path, "monitoring-ca") {
				t.Errorf("%s: MONITOR_CA_CERT %q, not the platform's monitoring CA", w.name, path)
			}
		case w.name == "redis-exporter":
			const flag = "--tls-server-ca-cert-file="
			path := ""
			for _, a := range w.pod.Containers[0].Args {
				if p, ok := strings.CutPrefix(a, flag); ok {
					path = p
				}
			}
			if !mountsConfigMap(w.pod, path, "monitoring-ca") {
				t.Errorf("redis-exporter: admits clients of %q, not of the platform's monitoring CA alone", path)
			}
		}
	}
}

// mountsConfigMap: the pod's first container reads path from the
// ConfigMap name.
func mountsConfigMap(pod podSpec, path, name string) bool {
	for _, m := range pod.Containers[0].VolumeMounts {
		if path == "" || filepath.Dir(path) != m.MountPath {
			continue
		}
		for _, v := range pod.Volumes {
			if v.Name == m.Name && v.ConfigMap != nil && v.ConfigMap.Name == name {
				return true
			}
		}
	}
	return false
}

// The Job restore runs as the migrate login, which owns no extension:
// the Job backup's dump leaves out pgvector's schema and extension, which
// provisioning makes (provision's TestABackupRestoresAsTheMigrateLogin
// restores such a dump).
func TestTheBackupLeavesOutWhatProvisioningMakes(t *testing.T) {
	t.Parallel()
	for _, w := range workloads(t, "overlays/instance") {
		if w.name != "backup" {
			continue
		}
		args := strings.Join(w.pod.Containers[0].Args, " ")
		if !strings.Contains(args, "--exclude-schema=pgvector") || !strings.Contains(args, "--exclude-extension=vector") {
			t.Errorf("backup: %s", args)
		}
		return
	}
	t.Error("no Job backup")
}

// The small profile's ResourceQuota holds what the instance runs: its
// Deployments at their replicas, the largest Job of deploy.sh's sequence
// and the surge pods of every Deployment, which deploy.sh rolls together,
// by requests and by limits, and no node port.
func TestTheQuotaHoldsTheSmallProfile(t *testing.T) {
	t.Parallel()
	objects := render(t, "overlays/instance")
	quotas := inNamespace(ofKind(objects, "ResourceQuota"), "aiyori-"+instanceName)
	if len(quotas) != 1 {
		t.Fatalf("%d ResourceQuotas in the instance's namespace, want 1", len(quotas))
	}
	hard := quotas[0].Spec.Hard
	if hard["services.nodeports"] != "0" || hard["services.loadbalancers"] != "1" {
		t.Errorf("services: %v, want no node port and web's load balancer", hard)
	}
	var pods int64 = 1 // a Job's
	for _, d := range ofKind(objects, "Deployment") {
		pods += int64(*d.Spec.Replicas) + surgePods(t, d)
	}
	if got, err := strconv.ParseInt(hard["pods"], 10, 64); err != nil || got < pods {
		t.Errorf("quota pods %s, below the %d the profile needs", hard["pods"], pods)
	}
	for _, kind := range []string{"requests", "limits"} {
		for _, r := range []string{"cpu", "memory"} {
			if want, got := profileNeeds(t, objects, kind, r), quantity(t, hard[kind+"."+r]); got < want {
				t.Errorf("quota %s.%s %s, below the %d the profile needs", kind, r, hard[kind+"."+r], want)
			}
		}
	}
}

// profileNeeds is the requests or limits (kind) of resource r that the
// rendered instance takes at most: its Deployments at their replicas, the
// largest Job and the surge pods of every Deployment.
func profileNeeds(t *testing.T, objects []object, kind, r string) int64 {
	t.Helper()
	var running, job, surge int64
	for _, o := range ofKind(objects, "Deployment", "Job") {
		var each int64
		for _, c := range o.Spec.Template.Spec.Containers {
			values := map[string]map[string]string{"requests": c.Resources.Requests, "limits": c.Resources.Limits}[kind]
			each += quantity(t, values[r])
		}
		switch {
		case o.Kind == "Job":
			job = max(job, each)
		case o.Spec.Replicas != nil:
			running += each * int64(*o.Spec.Replicas)
			surge += each * surgePods(t, o)
		}
	}
	return running + job + surge
}

// quantity is a CPU in millicores or a memory in bytes, as Kubernetes
// writes them in these manifests.
func quantity(t *testing.T, q string) int64 {
	t.Helper()
	q = strings.Trim(q, `"`)
	for suffix, factor := range map[string]float64{"m": 1, "Ki": 1 << 10, "Mi": 1 << 20, "Gi": 1 << 30} {
		if n, ok := strings.CutSuffix(q, suffix); ok {
			v, err := strconv.ParseFloat(n, 64)
			if err != nil {
				t.Fatalf("quantity %q: %v", q, err)
			}
			return int64(v * factor)
		}
	}
	v, err := strconv.ParseFloat(q, 64)
	if err != nil {
		t.Fatalf("quantity %q: %v", q, err)
	}
	return int64(v * 1000) // cores
}

// An instance reads its keys only from its own SecretStore, never from a
// ClusterSecretStore, which every namespace of the cluster could name and
// so read another instance's keys.
func TestAnInstanceReadsOnlyItsOwnSecretStore(t *testing.T) {
	t.Parallel()
	secrets := ofKind(render(t, "overlays/instance"), "ExternalSecret")
	if len(secrets) == 0 {
		t.Fatal("no ExternalSecret")
	}
	for _, s := range secrets {
		if s.Spec.SecretStoreRef.Kind != "SecretStore" {
			t.Errorf("%s reads from a %s", s.Metadata.Name, s.Spec.SecretStoreRef.Kind)
		}
	}
}

// surgePods is how many pods a Deployment's rollout adds beside its
// replicas: none when it is recreated, else maxSurge (25 % by default,
// rounded up, as Kubernetes rounds it).
func surgePods(t *testing.T, d object) int64 {
	t.Helper()
	if d.Spec.Strategy.Type == "Recreate" {
		return 0
	}
	surge := d.Spec.Strategy.RollingUpdate.MaxSurge
	if surge == "" {
		surge = "25%"
	}
	if p, ok := strings.CutSuffix(surge, "%"); ok {
		percent, err := strconv.Atoi(p)
		if err != nil {
			t.Fatalf("%s: maxSurge %q", d.Metadata.Name, surge)
		}
		return int64((*d.Spec.Replicas*percent + 99) / 100)
	}
	n, err := strconv.Atoi(surge)
	if err != nil {
		t.Fatalf("%s: maxSurge %q", d.Metadata.Name, surge)
	}
	return int64(n)
}

// Every leaf an instance's workloads present, of the internal CA or the
// platform's database issuer, lasts 30 days renewed 10 before, as the
// Compose leaves (internal/pki): a copied key is good for 30 days at most.
func TestInstanceLeavesLastThirtyDays(t *testing.T) {
	t.Parallel()
	for _, c := range ofKind(render(t, "overlays/instance"), "Certificate") {
		if issuer := c.Spec.IssuerRef.Name; c.Spec.IsCA || issuer != "internal-ca" && issuer != databaseIssuer {
			continue // the public certificate is the ACME issuer's to time
		}
		if c.Spec.Duration != "720h" || c.Spec.RenewBefore != "240h" {
			t.Errorf("%s: duration %s, renewBefore %s, want 720h and 240h", c.Metadata.Name, c.Spec.Duration, c.Spec.RenewBefore)
		}
	}
}

// The scrape of the instances in OPERATIONS finds the pod of the monthly
// audit check while it runs, by the name its Job gives it, and no longer
// once it ended: a pod that stays a target would alert for ever.
func TestThePlatformScrapesTheAuditCheckWhileItRuns(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("../OPERATIONS.md")
	if err != nil {
		t.Fatal(err)
	}
	_, block, found := strings.Cut(string(text), "   ```yaml\n   scrape_configs:\n")
	block, _, closed := strings.Cut(block, "   ```")
	var scrape struct {
		Configs []struct {
			Job     string `yaml:"job_name"`
			Relabel []struct {
				Labels []string `yaml:"source_labels"`
				Regex  string   `yaml:"regex"`
				Action string   `yaml:"action"`
			} `yaml:"relabel_configs"`
		} `yaml:"scrape_configs"`
	}
	if err := yaml.Unmarshal([]byte("   scrape_configs:\n"+block), &scrape); err != nil || !found || !closed {
		t.Fatalf("no scrape_configs in OPERATIONS.md: %v", err)
	}
	for _, c := range scrape.Configs {
		if c.Job != "audit-verify" {
			continue
		}
		keep := c.Relabel[0]
		if keep.Action != "keep" || !strings.HasSuffix(strings.Join(keep.Labels, ","), "_name,__meta_kubernetes_pod_phase") {
			t.Fatalf("keeps by %v", keep)
		}
		kept := regexp.MustCompile("^(?:" + keep.Regex + ")$")
		for _, job := range ofKind(render(t, "overlays/instance"), "Job") {
			name := job.Spec.Template.Metadata.Labels["app.kubernetes.io/name"]
			for _, phase := range []string{"Running", "Succeeded", "Failed"} {
				got := kept.MatchString(instanceNamespace + ";" + name + ";" + phase)
				if want := job.Metadata.Name == "audit-verify" && phase == "Running"; got != want {
					t.Errorf("a pod of %s that is %s is a target: %v", name, phase, got)
				}
			}
		}
		return
	}
	t.Error("OPERATIONS.md scrapes no audit-verify")
}
