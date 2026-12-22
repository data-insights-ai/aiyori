// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compose_test

import (
	"maps"
	"net"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type tlsClient struct {
	CAFile     string `yaml:"ca_file"`
	CertFile   string `yaml:"cert_file"`
	KeyFile    string `yaml:"key_file"`
	ServerName string `yaml:"server_name"`
	Insecure   bool   `yaml:"insecure_skip_verify"`
}

type scrapeConfig struct {
	JobName       string    `yaml:"job_name"`
	Scheme        string    `yaml:"scheme"`
	TLSConfig     tlsClient `yaml:"tls_config"`
	StaticConfigs []struct {
		Targets []string `yaml:"targets"`
	} `yaml:"static_configs"`
}

// monitored are the jobs Prometheus scrapes: Alertmanager, the roles and
// the exporters of PostgreSQL, Redis, the host and the public certificate.
var monitored = []string{"alertmanager", "api", "blackbox-exporter", "node-exporter", "postgres-exporter", "redis-exporter", "work"}

// Prometheus reads metrics and hands alerts to Alertmanager only over
// mutual TLS: it verifies each target against the internal CA under the
// target's own name and presents the monitor workload's certificate
// (ADR 0004).
func TestPrometheusScrapesOnlyOverMutualTLS(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("prometheus/prometheus.yml")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		ScrapeConfigs []scrapeConfig `yaml:"scrape_configs"`
		Alerting      struct {
			Alertmanagers []scrapeConfig `yaml:"alertmanagers"`
		} `yaml:"alerting"`
	}
	if err := yaml.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	var jobs []string
	for _, s := range slices.Concat(config.ScrapeConfigs, config.Alerting.Alertmanagers) {
		jobs = append(jobs, s.JobName)
		checkMutualTLS(t, s)
	}
	if want := append([]string{""}, monitored...); !slices.Equal(slices.Sorted(slices.Values(jobs)), want) {
		t.Errorf("Prometheus scrapes %v, want %v and one Alertmanager", jobs, monitored)
	}
}

func checkMutualTLS(t *testing.T, s scrapeConfig) {
	t.Helper()
	tls := s.TLSConfig
	if s.Scheme != "https" || tls.Insecure || tls.CAFile != "/run/certs/ca.crt" ||
		tls.CertFile != "/run/certs/tls.crt" || tls.KeyFile != "/run/certs/tls.key" {
		t.Errorf("%s: not mutual TLS with the monitor certificate: %+v", s.JobName, s)
	}
	for _, static := range s.StaticConfigs {
		for _, target := range static.Targets {
			if host, _, _ := net.SplitHostPort(target); host != tls.ServerName {
				t.Errorf("%s: target %s is verified as %q", s.JobName, target, tls.ServerName)
			}
		}
	}
}

// Every listener Prometheus calls but the roles' requires a client
// certificate of the internal CA and admits only Prometheus's
// (prometheus/web.yml): those services share networks with workloads
// that hold certificates of the same CA. Redis's exporter reads no such
// file; TestOnlyPrometheusReachesRedisExporter keeps it apart.
func TestMonitoringListenersAdmitOnlyPrometheus(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("prometheus/web.yml")
	if err != nil {
		t.Fatal(err)
	}
	var web struct {
		TLS struct {
			ClientCA    string   `yaml:"client_ca_file"`
			ClientAuth  string   `yaml:"client_auth_type"`
			AllowedSANs []string `yaml:"client_allowed_sans"`
			MinVersion  string   `yaml:"min_version"`
		} `yaml:"tls_server_config"`
	}
	if err := yaml.Unmarshal(raw, &web); err != nil {
		t.Fatal(err)
	}
	if c := web.TLS; c.ClientCA != "/run/certs/ca.crt" || c.ClientAuth != "RequireAndVerifyClientCert" ||
		!slices.Equal(c.AllowedSANs, []string{"spiffe://aiyori/monitor"}) || c.MinVersion != "TLS13" {
		t.Errorf("web.yml: %+v, want TLS 1.3 admitting only the monitor certificate", c)
	}
	services := load(t).Services
	for _, name := range []string{"alertmanager", "postgres-exporter", "node-exporter", "blackbox-exporter"} {
		s := services[name]
		mounted := slices.ContainsFunc(s.Volumes, func(v string) bool { return strings.HasPrefix(v, "./prometheus/web.yml:") })
		if !mounted || !slices.Contains(s.Volumes, "certs-"+name+":/run/certs:ro") {
			t.Errorf("%s: mounts %v, want web.yml and its own certificate", name, s.Volumes)
		}
	}
}

// Every alert names the section of deploy/OPERATIONS.md that says what to
// do, by the anchor GitHub and the handbook give its heading.
func TestEveryAlertLinksItsRunbook(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("prometheus/rules.yml")
	if err != nil {
		t.Fatal(err)
	}
	var rules struct {
		Groups []struct {
			Rules []struct {
				Alert       string            `yaml:"alert"`
				Annotations map[string]string `yaml:"annotations"`
			} `yaml:"rules"`
		} `yaml:"groups"`
	}
	if err := yaml.Unmarshal(raw, &rules); err != nil {
		t.Fatal(err)
	}
	anchors := operationsAnchors(t)
	const base = "https://github.com/data-insights-ai/aiyori/blob/main/deploy/OPERATIONS.md#"
	for _, g := range rules.Groups {
		for _, r := range g.Rules {
			anchor, ok := strings.CutPrefix(r.Annotations["runbook_url"], base)
			if !ok || !anchors[anchor] {
				t.Errorf("%s: runbook_url %q is no section of deploy/OPERATIONS.md", r.Alert, r.Annotations["runbook_url"])
			}
		}
	}
}

// operationsAnchors are the anchors of the headings of
// deploy/OPERATIONS.md: lower case, without punctuation, spaces as dashes.
func operationsAnchors(t *testing.T) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile("../OPERATIONS.md")
	if err != nil {
		t.Fatal(err)
	}
	punctuation := regexp.MustCompile(`[^a-z0-9 -]`)
	anchors := map[string]bool{}
	fenced := false
	for line := range strings.Lines(string(raw)) {
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
		}
		if heading, ok := strings.CutPrefix(strings.TrimLeft(line, "#"), " "); ok && !fenced && strings.HasPrefix(line, "#") {
			slug := punctuation.ReplaceAllString(strings.ToLower(strings.TrimSpace(heading)), "")
			anchors[strings.ReplaceAll(slug, " ", "-")] = true
		}
	}
	return anchors
}

// An internal port that leaves loopback serves mutual TLS and sits on the
// monitor network, so Prometheus reaches it. It listens on the service's
// other networks too; there its TLS admits only the monitor certificate
// and the service's own (internal/app/internaltls.go), so web or migrate
// with a valid certificate of the same CA is refused.
func TestOnlyMonitoredServicesOpenTheirInternalPort(t *testing.T) {
	t.Parallel()
	for name, s := range load(t).Services {
		host, open := s.Environment["INTERNAL_HOST"].(string)
		if !open || host == "" || strings.HasPrefix(host, "127.") {
			continue
		}
		if _, ok := s.Environment["TLS_CERT"].(string); !ok {
			t.Errorf("%s: internal port on %s without TLS", name, host)
		}
		if !slices.Contains(networkNames(t, s.Networks), "monitor") {
			t.Errorf("%s: internal port on %s but not on the monitor network", name, host)
		}
	}
}

// The collector receives traces only over mutual TLS: it serves its own
// certificate, requires a client certificate of the internal CA, reloads
// both, and forwards over verified TLS (ADR 0004).
func TestCollectorReceivesOnlyOverMutualTLS(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("collector/collector.yaml")
	if err != nil {
		t.Fatal(err)
	}
	type tlsSettings struct {
		CertFile     string `yaml:"cert_file"`
		KeyFile      string `yaml:"key_file"`
		ClientCAFile string `yaml:"client_ca_file"`
		ClientCARe   bool   `yaml:"client_ca_file_reload"`
		Reload       string `yaml:"reload_interval"`
		MinVersion   string `yaml:"min_version"`
		Insecure     bool   `yaml:"insecure"`
		SkipVerify   bool   `yaml:"insecure_skip_verify"`
	}
	var config struct {
		Receivers map[string]struct {
			Protocols map[string]struct {
				TLS *tlsSettings `yaml:"tls"`
			} `yaml:"protocols"`
		} `yaml:"receivers"`
		Exporters map[string]struct {
			TLS *tlsSettings `yaml:"tls"`
		} `yaml:"exporters"`
	}
	if err := yaml.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	want := tlsSettings{CertFile: "/run/certs/tls.crt", KeyFile: "/run/certs/tls.key", ClientCAFile: "/run/certs/ca.crt",
		ClientCARe: true, Reload: "1m", MinVersion: "1.3"}
	for name, r := range config.Receivers {
		for protocol, p := range r.Protocols {
			if p.TLS == nil || *p.TLS != want {
				t.Errorf("receiver %s/%s: TLS %+v, want %+v", name, protocol, p.TLS, want)
			}
		}
	}
	for name, e := range config.Exporters {
		if e.TLS == nil || e.TLS.Insecure || e.TLS.SkipVerify {
			t.Errorf("exporter %s does not verify its upstream", name)
		}
	}
	collector := load(t).Services["collector"]
	if !slices.Contains(collector.Volumes, "certs-collector:/run/certs:ro") {
		t.Errorf("collector mounts %v, want its own certificate", collector.Volumes)
	}
}

// BackupTooOld reads what backup.sh and schedule.sh record: node-exporter
// collects the files of .state/metrics, mounted read-only, and the rule
// compares the series the two scripts write there.
func TestBackupTooOldReadsWhatBackupRecords(t *testing.T) {
	t.Parallel()
	node := load(t).Services["node-exporter"]
	if !slices.Contains(node.Volumes, "${AIYORI_STATE:-./.state}/metrics:/run/textfile:ro") ||
		!slices.Contains(node.Command, "--collector.textfile.directory=/run/textfile") {
		t.Errorf("node-exporter: volumes %v, command %v; want .state/metrics read-only as its textfile directory", node.Volumes, node.Command)
	}
	expr := alertExpr(t, "BackupTooOld")
	// A host that never records a backup fires too, counted from the time
	// schedule.sh first scheduled one, and only while no backup is
	// recorded.
	for script, metrics := range map[string][]string{
		"backup.sh":   {"aiyori_backup_last_success_timestamp_seconds", "aiyori_backup_max_age_seconds"},
		"schedule.sh": {"aiyori_backup_scheduled_timestamp_seconds", "aiyori_backup_scheduled_max_age_seconds"},
	} {
		written, err := os.ReadFile(script)
		if err != nil {
			t.Fatal(err)
		}
		for _, metric := range metrics {
			if !strings.Contains(expr, metric+`{job="node-exporter"}`) || !strings.Contains(string(written), `"`+metric+" ") {
				t.Errorf("BackupTooOld and %s disagree on %s: %s", script, metric, expr)
			}
		}
	}
	if !strings.Contains(expr, `unless on(job, instance) aiyori_backup_last_success_timestamp_seconds{job="node-exporter"}`) {
		t.Errorf("BackupTooOld fires from the schedule's time even after a backup was recorded: %s", expr)
	}
}

// alertExpr is the expression of the alert name in rules.yml.
func alertExpr(t *testing.T, name string) string {
	t.Helper()
	expr, ok := alertExprs(t)[name]
	if !ok {
		t.Fatalf("no alert %s", name)
	}
	return expr
}

// alertExprs are the expressions of rules.yml by alert.
func alertExprs(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile("prometheus/rules.yml")
	if err != nil {
		t.Fatal(err)
	}
	var rules struct {
		Groups []struct {
			Rules []struct {
				Alert string `yaml:"alert"`
				Expr  string `yaml:"expr"`
			} `yaml:"rules"`
		} `yaml:"groups"`
	}
	if err := yaml.Unmarshal(raw, &rules); err != nil {
		t.Fatal(err)
	}
	exprs := map[string]string{}
	for _, g := range rules.Groups {
		for _, r := range g.Rules {
			exprs[r.Alert] = r.Expr
		}
	}
	return exprs
}

// The alerts on what the host's scripts do read the series those scripts
// record: a renamed one would leave its alert silent.
func TestHostAlertsReadWhatTheScriptsRecord(t *testing.T) {
	t.Parallel()
	for metric, c := range map[string]struct{ script, alert string }{
		"aiyori_backup_copy_last_success_timestamp_seconds":       {"schedule.sh", "BackupCopyFailing"},
		"aiyori_wal_archive_prune_last_success_timestamp_seconds": {"schedule.sh", "WALArchivePruneFailing"},
		"aiyori_wal_archive_last_success_timestamp_seconds":       {"schedule.sh", "WALArchiveFailing"},
		"aiyori_wal_base_last_success_timestamp_seconds":          {"schedule.sh", "WALArchiveFailing"},
		"aiyori_audit_verify_failed":                              {"deploy.sh", "AuditVerifyFailing"},
		"aiyori_audit_verify_last_success_timestamp_seconds":      {"deploy.sh", "AuditVerifyTooOld"},
		"aiyori_audit_anchor_waived_timestamp_seconds":            {"deploy.sh", "AuditAnchorWaived"},
		"aiyori_compose_host":                                     {"deploy.sh", "BackupNotScheduled"},
	} {
		expr := alertExpr(t, c.alert)
		script := readFile(t, c.script)
		written := strings.Contains(script, "TYPE "+metric+" gauge") || strings.Contains(script, `"`+metric+`"`)
		if !written || !strings.Contains(expr, metric+`{job="node-exporter"}`) {
			t.Errorf("%s and %s disagree on %s: %s", c.alert, c.script, metric, expr)
		}
	}
}

// Every job Prometheus scrapes, on a host and in a cluster, has an alert
// on its up series at 0. One found by DNS loses the series with its last
// pod, so its alert asks for its absence too; the monthly audit check,
// which is a target only while it runs, is the exception.
func TestEveryScrapedJobHasAnAlertWhenItIsDown(t *testing.T) {
	t.Parallel()
	exprs := strings.Join(slices.Collect(maps.Values(alertExprs(t))), "\n")
	for _, file := range []string{"prometheus/prometheus.yml", "../kubernetes/base/prometheus/prometheus.yml"} {
		var config struct {
			ScrapeConfigs []struct {
				JobName string `yaml:"job_name"`
				DNS     []any  `yaml:"dns_sd_configs"`
			} `yaml:"scrape_configs"`
		}
		if err := yaml.Unmarshal([]byte(readFile(t, file)), &config); err != nil {
			t.Fatal(err)
		}
		for _, s := range config.ScrapeConfigs {
			if !regexp.MustCompile(`up\{job=~?"([a-z|-]+\|)?` + s.JobName + `(\|[a-z|-]+)?"\} == 0`).MatchString(exprs) {
				t.Errorf("%s: no alert when %s is down", file, s.JobName)
			}
			if len(s.DNS) > 0 && s.JobName != "audit-verify" && !strings.Contains(exprs, `absent(up{job="`+s.JobName+`"})`) {
				t.Errorf("%s: no alert when no pod of %s is left", file, s.JobName)
			}
		}
	}
}
