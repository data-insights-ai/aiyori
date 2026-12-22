// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package compose_test checks that compose.yaml keeps the properties
// docs/adr/0004-internal-mtls.md and docs/explanation/security.md rely on.
// A change that weakens one of them fails here and must change the
// decision first.
package compose_test

import (
	"maps"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/data-insights-ai/aiyori/deploy/compose/composefile"
)

// Exactly these networks per service: each sits only where it must.
var wantNetworks = map[string][]string{
	"certs":       nil,
	"certs-renew": nil,
	"postgres":    {"db"},
	"redis":       {"cache"},
	"migrate":     {"db"},
	"rekey":       {"db"},
	"audit-prune": {"db"},
	"api":         {"cache", "db", "edge", "egress", "monitor", "work-api"},
	"work":        {"cache", "db", "egress", "monitor", "sandbox-control", "work-api"},
	"web":         {"edge", "public"},
	"prometheus":  {"monitor", "redis-metrics"},
	"collector":   {"egress", "monitor"},
	// Alertmanager mails over egress; the exporters reach what they
	// measure, blackbox-exporter web on edge for the public certificate.
	"alertmanager":      {"egress", "monitor"},
	"postgres-exporter": {"db", "monitor"},
	"redis-exporter":    {"cache", "redis-metrics"},
	"node-exporter":     {"monitor"},
	"blackbox-exporter": {"edge", "monitor"},
	// OpenSandbox's servers: the work role calls them, they reach their
	// sandboxes' execd and Docker through docker-proxy; the proxy is
	// internet sandboxes' only way out (docs/explanation/agent-tools.md).
	"opensandbox-1":          {"docker-api", "sandbox-control", "sandboxes-1"},
	"opensandbox-2":          {"docker-api", "sandbox-control", "sandboxes-2"},
	"opensandbox-internet-1": {"docker-api", "sandbox-control", "sandboxes-internet-1"},
	"opensandbox-internet-2": {"docker-api", "sandbox-control", "sandboxes-internet-2"},
	"docker-proxy":           {"docker-api"},
	"sandbox-proxy":          {"egress", "sandboxes-internet-1", "sandboxes-internet-2"},
}

// certVolumes are what the certificate jobs write: the CA and each
// service's certificates.
var certVolumes = []string{
	"ca", "certs-alertmanager", "certs-api", "certs-audit-retention", "certs-blackbox-exporter", "certs-collector",
	"certs-migrate", "certs-monitor", "certs-node-exporter", "certs-postgres", "certs-postgres-exporter", "certs-redis",
	"certs-redis-exporter", "certs-web", "certs-work",
}

// The volumes each service may write; every other mount is read-only.
// Only the api and the work role (its purge) hold attachments, and nothing
// else of theirs is writable.
var wantWritable = map[string][]string{
	"certs":        certVolumes,
	"certs-renew":  certVolumes,
	"postgres":     {"postgres"},
	"api":          {"attachments"},
	"work":         {"attachments"},
	"web":          {"caddy-config", "caddy-data"},
	"prometheus":   {"prometheus"},
	"alertmanager": {"alertmanager"},
	// The Docker API, which creates the sandboxes; only docker-proxy holds
	// it (TestOnlyTheDockerProxyHoldsTheDockerSocket).
	"docker-proxy": {dockerSocket},
}

// Services that may run as root, and why.
var rootAllowed = map[string]string{
	"certs":       "hands each key to its workload's group; has no network",
	"certs-renew": "hands each key to its workload's group; has no network",
}

var pinnedImage = regexp.MustCompile(`^[a-z0-9._/-]+:[\w.-]+@sha256:[0-9a-f]{64}$`)

// ownImage is an image this repository builds, named by a variable.
var ownImage = regexp.MustCompile(`^\$\{AIYORI_(IMAGE:-aiyori|WEB_IMAGE:-aiyori-web|POSTGRES_IMAGE:-aiyori-postgres):dev\}$`)

func load(t *testing.T) composefile.File {
	t.Helper()
	f, err := composefile.Load("compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestEveryServiceIsHardened(t *testing.T) {
	t.Parallel()
	for name, s := range load(t).Services {
		t.Run(name, func(t *testing.T) { checkHardened(t, name, s) })
	}
}

func checkHardened(t *testing.T, name string, s composefile.Service) {
	t.Helper()
	if !s.ReadOnly {
		t.Error("root file system is writable (read_only: true)")
	}
	if !slices.Equal(s.CapDrop, []string{"ALL"}) {
		t.Errorf("cap_drop is %v, want [ALL]", s.CapDrop)
	}
	if !slices.Contains(s.SecurityOpt, "no-new-privileges:true") {
		t.Error("no-new-privileges is missing")
	}
	if s.Privileged {
		t.Error("privileged")
	}
	if s.NetworkMode == "host" {
		t.Error("host network")
	}
	if _, ok := rootAllowed[name]; !ok && (s.User == "" || strings.HasPrefix(s.User, "0:") || s.User == "0") {
		t.Errorf("runs as root (user %q)", s.User)
	}
	if len(s.CapAdd) > 0 && rootAllowed[name] == "" {
		t.Errorf("adds capabilities %v", s.CapAdd)
	}
	if !pinnedImage.MatchString(s.Image) && !ownImage.MatchString(s.Image) {
		t.Errorf("image %q is not pinned by digest", s.Image)
	}
	if s.Logging.Driver != "json-file" || s.Logging.Options["max-size"] == "" || s.Logging.Options["max-file"] == "" {
		t.Errorf("logging %+v, want json-file with max-size and max-file", s.Logging)
	}
	checkLimits(t, s)
}

// outbound names the networks with a route out and their only members:
// public for web, egress for the api's calls to integrations and sign-on,
// the work role's to the model providers, the collector's to the
// operator's trace backend and Alertmanager's to the operator's mail
// server (docs/adr/0013-egress.md) and the proxy of
// internet sandboxes (docs/explanation/agent-tools.md).
var outbound = map[string][]string{"public": {"web"}, "egress": {"alertmanager", "api", "collector", "sandbox-proxy", "work"}}

func TestOnlyWebIsReachableFromOutside(t *testing.T) {
	t.Parallel()
	f := load(t)
	for name, s := range f.Services {
		if len(s.Ports) > 0 && name != "web" {
			t.Errorf("%s publishes ports %v", name, s.Ports)
		}
	}
	for name, n := range f.Networks {
		if _, ok := outbound[name]; !ok && !n.Internal {
			t.Errorf("network %s is not internal", name)
		}
	}
}

func TestEveryServiceSitsOnlyOnItsNetworks(t *testing.T) {
	t.Parallel()
	f := load(t)
	for name, s := range f.Services {
		want, known := wantNetworks[name]
		if !known {
			t.Errorf("%s: new service; add its networks to wantNetworks", name)
			continue
		}
		got := networkNames(t, s.Networks)
		if want == nil && s.NetworkMode != "none" {
			t.Errorf("%s: network_mode is %q, want none", name, s.NetworkMode)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: networks %v, want %v", name, got, want)
		}
	}
}

func TestOnlyDataVolumesAreWritable(t *testing.T) {
	t.Parallel()
	for name, s := range load(t).Services {
		var writable []string
		for _, v := range s.Volumes {
			if source, _, _ := strings.Cut(v, ":"); !strings.HasSuffix(v, ":ro") {
				writable = append(writable, source)
			}
		}
		slices.Sort(writable)
		if !slices.Equal(writable, wantWritable[name]) {
			t.Errorf("%s: writable mounts %v, want %v", name, writable, wantWritable[name])
		}
	}
}

func TestInternalConnectionsVerifyTheirPeer(t *testing.T) {
	t.Parallel()
	for name, s := range load(t).Services {
		for _, problem := range composefile.DatabaseURLProblems(s.Env(func(string) (string, bool) { return "", false })) {
			t.Errorf("%s: %v", name, problem)
		}
	}
}

// networkNames reads both forms Compose allows: a list of names or a map
// from name to settings.
func networkNames(t *testing.T, node yaml.Node) []string {
	t.Helper()
	var names []string
	switch node.Kind {
	case 0:
		return nil
	case yaml.SequenceNode:
		if err := node.Decode(&names); err != nil {
			t.Fatal(err)
		}
	case yaml.MappingNode:
		for i := 0; i < len(node.Content); i += 2 {
			names = append(names, node.Content[i].Value)
		}
	default:
		t.Fatalf("networks has an unexpected form")
	}
	slices.Sort(names)
	return names
}

// A network with a route out has exactly its members, so nothing but web
// is reachable from outside and nothing but the members of egress reach
// out.
func TestOutboundNetworksHaveOnlyTheirMembers(t *testing.T) {
	t.Parallel()
	f := load(t)
	for network, member := range outbound {
		var members []string
		for name, s := range f.Services {
			if slices.Contains(networkNames(t, s.Networks), network) {
				members = append(members, name)
			}
		}
		slices.Sort(members)
		if !slices.Equal(members, member) {
			t.Errorf("network %s: members %v, want %v", network, members, member)
		}
	}
}

// PostgreSQL admits the superuser only over the socket by peer and every
// other login only over TLS with a client certificate.
func TestPostgresAcceptsOnlyPeerAndCertificates(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("postgres/pg_hba.conf")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(data)) {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		local := len(fields) >= 4 && fields[0] == "local" && fields[3] == "peer"
		cert := len(fields) >= 5 && fields[0] == "hostssl" && fields[4] == "cert"
		if !local && !cert {
			t.Errorf("pg_hba.conf: %q is neither local … peer nor hostssl … cert", strings.TrimSpace(line))
		}
	}
}

// TestRedisKeepsNothingOnDisk: what Redis holds may be lost, and some of
// it is personal data that must expire with it, the answers of slash
// commands (docs/explanation/security.md), so no snapshot and no
// append-only file ever keeps it.
func TestRedisKeepsNothingOnDisk(t *testing.T) {
	t.Parallel()
	if settings := redisSettings(t); settings["save"] != `""` || settings["appendonly"] != "no" {
		t.Errorf("redis.conf: save %s, appendonly %s; want save \"\" and appendonly no", settings["save"], settings["appendonly"])
	}
}

// Redis refuses writes below its container's memory limit and never
// evicts a key: an evicted rate limit or budget would let a client past
// it (redis.conf).
func TestRedisStaysBelowItsMemoryLimit(t *testing.T) {
	t.Parallel()
	settings := redisSettings(t)
	maxmemory := size(strings.TrimSuffix(settings["maxmemory"], "b"))
	if limit := size(load(t).Services["redis"].MemLimit); maxmemory == 0 || maxmemory >= limit*9/10 {
		t.Errorf("redis.conf: maxmemory %q, want below 90%% of mem_limit %d", settings["maxmemory"], limit)
	}
	if settings["maxmemory-policy"] != "noeviction" {
		t.Errorf("redis.conf: maxmemory-policy %q, want noeviction", settings["maxmemory-policy"])
	}
}

func redisSettings(t *testing.T) map[string]string {
	t.Helper()
	data, err := os.ReadFile("redis/redis.conf")
	if err != nil {
		t.Fatal(err)
	}
	settings := map[string]string{}
	for line := range strings.Lines(string(data)) {
		if name, value, ok := strings.Cut(strings.TrimSpace(line), " "); ok && !strings.HasPrefix(name, "#") {
			settings[name] = value
		}
	}
	return settings
}

// TestWebImageShipsOnlyTheBuild keeps development tools out of the web
// image: it copies the built app (web/dist) and the built documentation
// site (docs/.vitepress/dist) and nothing else of web/ or docs/, so no
// node_modules, and with them no tool licensed only for development use
// (web/scripts/check-licenses.mjs --dev), reach a shipped artifact.
func TestWebImageShipsOnlyTheBuild(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../web/Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(raw)) {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch strings.ToUpper(fields[0]) {
		case "ADD":
			t.Errorf("web image: %q: use COPY of the builds only", strings.TrimSpace(line))
		case "COPY":
			for _, src := range fields[1 : len(fields)-1] {
				if strings.HasPrefix(src, "web/") && src != "web/dist/" {
					t.Errorf("web image copies %s; only web/dist/ ships", src)
				}
				if strings.HasPrefix(src, "docs/") && src != "docs/.vitepress/dist/" {
					t.Errorf("web image copies %s; only docs/.vitepress/dist/ ships", src)
				}
			}
		}
	}
}

// Every key, key-encryption key and password of a service comes from a
// Compose secret it mounts (a TLS key from its certificate volume), never from the environment's text, so none
// shows in `docker inspect` (docs/explanation/security.md, Secrets).
func TestKeysComeOnlyFromSecretFiles(t *testing.T) {
	t.Parallel()
	secret := regexp.MustCompile(`(_KEY|_KEK|_KEYS_OLDER|_KEKS_OLDER|PASSWORD)$`)
	for name, s := range load(t).Services {
		for env, value := range s.Environment {
			// A workload's TLS key is a file of its certificate volume.
			if path, _ := value.(string); secret.MatchString(env) && !strings.HasPrefix(path, "/run/certs/") {
				t.Errorf("%s: %s is set in the environment; mount it as %s_FILE", name, env, env)
			}
			file, ok := strings.CutSuffix(env, "_FILE")
			path, _ := value.(string)
			mounted, isSecret := strings.CutPrefix(path, "/run/secrets/")
			if ok && secret.MatchString(file) && (!isSecret || !slices.Contains(s.Secrets, mounted)) {
				t.Errorf("%s: %s is %q, not a secret the service mounts", name, env, path)
			}
		}
	}
	// The api seals and opens sign-on secrets and only seals AI keys, with
	// their public key; the work role opens the AI keys, never a sign-on
	// secret; rekey re-wraps both for the api (docs/explanation/assistants.md#who-pays).
	priv := func(secrets, public string) map[string]string {
		return map[string]string{"SECRETS_KEK_FILE": secrets, "AI_KEYS_KEK_FILE": "/run/secrets/ai_keys_kek",
			"AI_KEYS_PRIVATE_KEY_FILE": "/run/secrets/ai_keys_private_key", "AI_KEYS_PUBLIC_KEY_FILE": public}
	}
	want := map[string]map[string]string{"work": priv("", ""), "rekey": priv("/run/secrets/secrets_kek", "/run/secrets/ai_keys_public_key"),
		"api": {"SECRETS_KEK_FILE": "/run/secrets/secrets_kek",
			"AI_KEYS_PUBLIC_KEY_FILE": "/run/secrets/ai_keys_public_key", "AI_KEYS_PRIVATE_KEY_FILE": "", "AI_KEYS_KEK_FILE": ""}}
	for name, keys := range want {
		for env, path := range keys {
			if got, _ := load(t).Services[name].Environment[env].(string); got != path {
				t.Errorf("%s: %s is %q, want %q", name, env, got, path)
			}
		}
	}
}

// Exactly these secrets per service, sorted: each holds only the keys it
// uses. The fallback provider key is the work role's alone, which pays
// with it; the api only learns that it exists. The work role holds no
// audit chain key: it hands its entries to the api, which seals them, so
// taken over it cannot seal one in a person's name (ADR 0011). It deletes
// files but reads none, and holds neither the storage, the realtime, the integration, the
// sign-on key-encryption nor the api's Redis key.
var wantSecrets = map[string][]string{
	"postgres": {"postgres_password"},
	"redis":    {"redis_ops_password", "redis_users_acl"},
	"api": {"ai_keys_public_key", "audit_chain_key", "audit_chain_keys_older", "audit_cursor_key", "audit_cut_signing_key",
		"audit_retention_key", "audit_target_key", "integration_key",
		"realtime_signing_key", "redis_api_password", "secrets_kek", "secrets_keks_older", "smtp_password", "storage_encryption_key", "vapid_private_key"},
	"work": {"ai_keys_kek", "ai_keys_keks_older", "ai_keys_private_key", "ai_keys_private_keys_older", "ai_organization_key", "audit_target_key",
		"opensandbox_1_api_key", "opensandbox_2_api_key", "opensandbox_internet_1_api_key", "opensandbox_internet_2_api_key",
		"redis_work_password", "sandbox_proxy_secret"},
	// sandbox-proxy verifies the credentials of runs the work role signs.
	"sandbox-proxy": {"sandbox_proxy_secret"},
	// Each OpenSandbox server holds the key the work role calls it with.
	"opensandbox-1":          {"opensandbox_1_api_key"},
	"opensandbox-2":          {"opensandbox_2_api_key"},
	"opensandbox-internet-1": {"opensandbox_internet_1_api_key"},
	"opensandbox-internet-2": {"opensandbox_internet_2_api_key"},
	// audit-prune checks a cut and seals what it removed; it holds no chain
	// key, so it cannot rewrite the chain (ADR 0016).
	"audit-prune": {"audit_cut_verifying_key", "audit_retention_key"},
	// rekey re-wraps for the api, with the key-encryption keys alone.
	"rekey": {"ai_keys_kek", "ai_keys_keks_older", "ai_keys_private_key", "ai_keys_private_keys_older", "ai_keys_public_key", "secrets_kek", "secrets_keks_older"},
	// Alertmanager mails through the api's SMTP server; the Redis exporter
	// logs in as its own ACL user.
	"alertmanager":   {"smtp_password"},
	"redis-exporter": {"redis_exporter_passwords"},
}

func TestEveryServiceMountsOnlyItsSecrets(t *testing.T) {
	t.Parallel()
	for name, s := range load(t).Services {
		got := slices.Sorted(slices.Values(s.Secrets))
		if !slices.Equal(got, wantSecrets[name]) {
			t.Errorf("%s: secrets %v, want %v", name, got, wantSecrets[name])
		}
	}
}

// Each workload logs in to PostgreSQL as a login of its own, so each holds
// only the rights its code uses (internal/app/migrations/rights*.txt and
// each module's Schema.Rights).
func TestEveryWorkloadHasALoginOfItsOwn(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("postgres/pg_ident.conf")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for line := range strings.Lines(string(data)) {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[0] == "workloads" {
			got[fields[1]] = fields[2]
		}
	}
	want := map[string]string{
		"migrate": "aiyori_migrate", "api": "aiyori_app", "work": "aiyori_work", "audit-retention": "aiyori_audit_retention",
		"postgres-exporter": "aiyori_monitor",
	}
	if !maps.Equal(got, want) {
		t.Errorf("pg_ident.conf maps %v, want %v", got, want)
	}
}

// Only audit-prune connects as the login that may delete audit entries.
func TestOnlyAuditPruneUsesTheDeletingLogin(t *testing.T) {
	t.Parallel()
	for name, s := range load(t).Services {
		dsn, _ := s.Environment["DATABASE_URL"].(string)
		if strings.Contains(dsn, "user=aiyori_audit_retention") != (name == "audit-prune") {
			t.Errorf("%s: only audit-prune connects as aiyori_audit_retention", name)
		}
	}
}

// ownRange holds every network's subnet; dockerPools are Docker's default
// address pools, from which another project's network may take any
// subnet that is not fixed.
var (
	ownRange    = netip.MustParsePrefix("10.213.0.0/16")
	dockerPools = []netip.Prefix{netip.MustParsePrefix("172.17.0.0/16"), netip.MustParsePrefix("172.18.0.0/15"),
		netip.MustParsePrefix("172.20.0.0/14"), netip.MustParsePrefix("172.24.0.0/13"), netip.MustParsePrefix("192.168.0.0/16")}
)

// Every network of compose.yaml and demo.yaml has one fixed IPv4 subnet
// of its own in ownRange, outside Docker's default pools, so no other
// project's network takes it and none of ours waits on the pool.
func TestEveryNetworkHasItsOwnFixedSubnet(t *testing.T) {
	t.Parallel()
	var seen []netip.Prefix
	for _, f := range []composefile.File{load(t), loadDemo(t)} {
		for name, n := range f.Networks {
			if len(n.IPAM.Config) != 1 {
				t.Errorf("network %s: %d subnets, want one fixed", name, len(n.IPAM.Config))
				continue
			}
			p, err := netip.ParsePrefix(n.IPAM.Config[0].Subnet)
			switch {
			case err != nil || !p.Addr().Is4():
				t.Errorf("network %s: subnet %q is no IPv4 prefix", name, n.IPAM.Config[0].Subnet)
				continue
			case p.Bits() < ownRange.Bits() || !ownRange.Contains(p.Addr()):
				t.Errorf("network %s: subnet %s is not in %s", name, p, ownRange)
			case slices.ContainsFunc(dockerPools, p.Overlaps):
				t.Errorf("network %s: subnet %s lies in Docker's default pools", name, p)
			case slices.ContainsFunc(seen, p.Overlaps):
				t.Errorf("network %s: subnet %s overlaps another network's", name, p)
			}
			seen = append(seen, p)
		}
	}
}

// TestWebAlwaysServesTLS keeps PUBLIC_TLS from turning TLS off: unset or
// empty it is Caddy's internal CA, and the Caddyfile's tls directive takes
// it as that CA, a certificate and key or an ACME e-mail address, which
// validates only by TLS-ALPN-01 (OPERATIONS.md).
func TestWebAlwaysServesTLS(t *testing.T) {
	t.Parallel()
	web := load(t).Services["web"]
	for _, value := range []string{"", "\x00unset"} {
		got := web.Env(func(name string) (string, bool) {
			if name != "PUBLIC_TLS" || value == "\x00unset" {
				return "", false
			}
			return value, true
		})["PUBLIC_TLS"]
		if got != "internal" {
			t.Errorf("web's PUBLIC_TLS is %q with the variable %q; want internal", got, value)
		}
	}
	caddy, err := os.ReadFile("../web/Caddyfile")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{
		"import certificate_{$PUBLIC_TLS_KIND} {$PUBLIC_TLS:internal}",
		"(certificate_tls) {\n\ttls {args[:]}\n}",
		"\t\t\temail {args[0]}\n\t\t\tdisable_http_challenge\n",
	} {
		if !strings.Contains(string(caddy), part) {
			t.Errorf("the Caddyfile lacks %q: its certificate comes from PUBLIC_TLS, defaulting to internal", part)
		}
	}
	checkTLSKinds(t)
}

// checkTLSKinds runs the part of reload-on-renewal.sh that names
// PUBLIC_TLS's kind: an e-mail address is ACME, which the Caddyfile
// limits to TLS-ALPN-01, and everything else Caddy's tls directive.
func checkTLSKinds(t *testing.T) {
	t.Helper()
	script, err := os.ReadFile("../web/reload-on-renewal.sh")
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(string(script), "case \"${PUBLIC_TLS")
	end := strings.Index(string(script), "export PUBLIC_TLS_KIND\n")
	if start < 0 || end < start {
		t.Fatal("reload-on-renewal.sh names no PUBLIC_TLS_KIND")
	}
	kind := string(script[start:end]) + `printf %s "$PUBLIC_TLS_KIND"`
	for value, want := range map[string]string{
		"": "tls", "internal": "tls", "ops@example.org": "acme",
		"/run/public-tls/tls.crt /run/public-tls/tls.key": "tls", "/certs/ops@example.org.crt /certs/ops@example.org.key": "tls",
	} {
		cmd := exec.CommandContext(t.Context(), "sh", "-c", kind)
		cmd.Env = []string{"PUBLIC_TLS=" + value}
		if got, err := cmd.Output(); err != nil || string(got) != want {
			t.Errorf("PUBLIC_TLS %q: kind %q, %v; want %s", value, got, err, want)
		}
	}
}

// TestThePageMayUseTheMicrophoneOnly keeps the page's Permissions-Policy
// to what the app uses (docs/explanation/security.md, On a person's
// device): the microphone for dictation, for the page's own origin alone,
// so no frame of another origin may listen; never the camera or the
// location.
func TestThePageMayUseTheMicrophoneOnly(t *testing.T) {
	t.Parallel()
	caddy, err := os.ReadFile("../web/Caddyfile")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"camera=()", "microphone=(self)", "geolocation=()"} {
		if !strings.Contains(string(caddy), want) {
			t.Errorf("the Caddyfile's Permissions-Policy lacks %s", want)
		}
	}
}

// TestWebDropsSlowClients keeps Caddy from holding a connection whose
// client sends its headers a line at a time, or keeps it open idle, for
// longer than a real browser needs. The body has no read deadline here:
// uploads and imports stream, and the api's transfer deadlines bound them.
func TestWebDropsSlowClients(t *testing.T) {
	t.Parallel()
	caddy, err := os.ReadFile("../web/Caddyfile")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"read_header 10s", "idle 2m"} {
		if !strings.Contains(string(caddy), want) {
			t.Errorf("the Caddyfile's timeouts lack %s", want)
		}
	}
	if strings.Contains(string(caddy), "read_body") {
		t.Error("the Caddyfile sets read_body, which would cut off slow uploads")
	}
}

// TestLoginsEndRunawayStatements keeps a statement or a transaction of the
// api or the work role from holding a connection without end (init.sql
// says why each value): an open transaction holds back the cursor of
// syncChanges for the whole cluster (ADR 0032). An operator's
// command on the api's login lifts the api's minute on its own
// connections (internal/app, TestCommandsOutlastTheAPIsStatementTimeout).
func TestLoginsEndRunawayStatements(t *testing.T) {
	t.Parallel()
	init, err := os.ReadFile("postgres/init.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"ALTER ROLE aiyori_app SET statement_timeout = '60s';",
		"ALTER ROLE aiyori_work SET statement_timeout = '15min';",
		"ALTER ROLE aiyori_audit_retention SET statement_timeout = '15min';",
		"ALTER ROLE aiyori_app SET transaction_timeout = '5min';",
		"ALTER ROLE aiyori_work SET transaction_timeout = '20min';",
		"ALTER ROLE aiyori_audit_retention SET transaction_timeout = '30min';",
		"ALTER ROLE aiyori_app SET idle_in_transaction_session_timeout = '30s';",
		"ALTER ROLE aiyori_work SET idle_in_transaction_session_timeout = '30s';",
		"ALTER ROLE aiyori_audit_retention SET idle_in_transaction_session_timeout = '30s';",
	} {
		if !strings.Contains(string(init), want) {
			t.Errorf("init.sql lacks %s", want)
		}
	}
}

// rekey re-wraps after the migrations, and the api and the work role
// start only once it succeeded, so neither meets a value under a key it
// no longer holds and a failed rekey stops the start
// (deploy/OPERATIONS.md, Key-encryption keys).
func TestRekeyRunsBetweenTheMigrationsAndTheRoles(t *testing.T) {
	t.Parallel()
	services := load(t).Services
	for name, after := range map[string]string{"rekey": "migrate", "api": "rekey", "work": "rekey"} {
		if got := services[name].DependsOn[after].Condition; got != "service_completed_successfully" {
			t.Errorf("%s waits for %s %q, want service_completed_successfully", name, after, got)
		}
	}
}

// redis-exporter admits any certificate of the internal CA, as it cannot
// name peers, so only Prometheus reaches it: the two alone share the
// internal network redis-metrics, and the exporter listens only there, at
// an alias that network alone knows, not on cache (ADR 0004).
func TestOnlyPrometheusReachesRedisExporter(t *testing.T) {
	t.Parallel()
	f := load(t)
	var members []string
	for name, s := range f.Services {
		if slices.Contains(networkNames(t, s.Networks), "redis-metrics") {
			members = append(members, name)
		}
	}
	slices.Sort(members)
	if !slices.Equal(members, []string{"prometheus", "redis-exporter"}) || !f.Networks["redis-metrics"].Internal {
		t.Errorf("redis-metrics: members %v, internal %v; want only Prometheus and redis-exporter, internal",
			members, f.Networks["redis-metrics"].Internal)
	}
	exporter := f.Services["redis-exporter"]
	var networks map[string]struct {
		Aliases []string `yaml:"aliases"`
	}
	if err := exporter.Networks.Decode(&networks); err != nil {
		t.Fatal(err)
	}
	listen := ""
	for _, arg := range exporter.Command {
		if host, ok := strings.CutPrefix(arg, "--web.listen-address="); ok {
			listen, _, _ = strings.Cut(host, ":")
		}
	}
	for name, n := range networks {
		if slices.Contains(n.Aliases, listen) != (name == "redis-metrics") {
			t.Errorf("redis-exporter listens at %q, which network %s knows %v; want it on redis-metrics alone", listen, name, n.Aliases)
		}
	}
	if listen == "" || !slices.Contains(networks["redis-metrics"].Aliases, listen) {
		t.Errorf("redis-exporter listens at %q, want an alias of redis-metrics alone", listen)
	}
	for _, want := range []string{"--tls-server-ca-cert-file=/run/certs/ca.crt", "--disable-scrape-endpoint"} {
		if !slices.Contains(exporter.Command, want) {
			t.Errorf("redis-exporter: %v lacks %s", exporter.Command, want)
		}
	}
}

// Only the api seals the audit chain: the work role, the most exposed
// process, hands its entries to it and is given no audit key (ADR 0011).
func TestTheWorkRoleHoldsNoAuditChainKey(t *testing.T) {
	t.Parallel()
	for _, env := range []string{"AUDIT_CHAIN_KEY_FILE", "AUDIT_CHAIN_KEYS_OLDER_FILE", "AUDIT_CURSOR_KEY_FILE"} {
		if got, ok := load(t).Services["work"].Environment[env]; ok {
			t.Errorf("work: %s is %v; the work role hands its audit entries to the api", env, got)
		}
	}
}
