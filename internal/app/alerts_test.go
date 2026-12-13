// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/bds421/rho-kit/data/queue/riverqueue/v2"
	"github.com/bds421/rho-kit/security/v2/netutil"
	"go.yaml.in/yaml/v3"

	"github.com/data-insights-ai/aiyori/internal/app/auditing"
	"github.com/data-insights-ai/aiyori/internal/app/clienterrors"
	"github.com/data-insights-ai/aiyori/internal/app/settings"
)

type alertRules struct {
	Groups []struct {
		Rules []struct {
			Alert  string            `yaml:"alert"`
			Expr   string            `yaml:"expr"`
			For    string            `yaml:"for"`
			Labels map[string]string `yaml:"labels"`
		} `yaml:"rules"`
	} `yaml:"groups"`
}

func loadAlertRules(t *testing.T) alertRules {
	t.Helper()
	raw, err := os.ReadFile("../../deploy/compose/prometheus/rules.yml")
	if err != nil {
		t.Fatal(err)
	}
	var rules alertRules
	if err := yaml.Unmarshal(raw, &rules); err != nil {
		t.Fatal(err)
	}
	return rules
}

// Prometheus alerts on the same objectives the api checks itself.
func TestPrometheusAlertsOnTheServiceLevels(t *testing.T) {
	t.Parallel()
	rules := loadAlertRules(t)
	format := func(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
	want := map[string][]string{
		"availability": {"* " + format(settings.AvailabilityBudget) + ")", `status=~"5.."`},
		"latency":      {"* " + format(settings.LatencyBudget) + ")", `le="` + format(settings.LatencyThreshold) + `"`},
	}
	seen := map[string]int{}
	for _, group := range rules.Groups {
		for _, rule := range group.Rules {
			if rule.Labels["severity"] == "" {
				t.Errorf("%s has no severity", rule.Alert)
			}
			objective := rule.Labels["slo"]
			if objective == "" {
				continue
			}
			seen[objective]++
			for _, part := range want[objective] {
				if strings.Count(rule.Expr, part) != 2 {
					t.Errorf("%s: both windows must use %q", rule.Alert, part)
				}
			}
		}
	}
	for objective := range want {
		if seen[objective] != 2 {
			t.Errorf("objective %s has %d alerts, want a fast and a slow burn", objective, seen[objective])
		}
	}
}

// Redis is warned about at 80 % of its maxmemory for 10 minutes and paged
// at 95 %, before noeviction refuses the writes of rate limits and
// realtime; a Redis without maxmemory is named rather than left silent.
func TestPrometheusAlertsBeforeRedisIsFull(t *testing.T) {
	t.Parallel()
	ratio := "max(redis_memory_used_bytes) / max(redis_memory_max_bytes > 0) > "
	want := map[string]struct{ expr, pending, severity string }{
		"RedisMemoryHigh":      {ratio + "0.8", "10m", "ticket"},
		"RedisMemoryFull":      {ratio + "0.95", "2m", "page"},
		"RedisMemoryUnbounded": {"max(redis_memory_max_bytes) == 0", "10m", "ticket"},
	}
	for _, group := range loadAlertRules(t).Groups {
		for _, rule := range group.Rules {
			w, ok := want[rule.Alert]
			if !ok {
				continue
			}
			delete(want, rule.Alert)
			if rule.Expr != w.expr || rule.For != w.pending || rule.Labels["severity"] != w.severity {
				t.Errorf("%s: %q for %s %s, want %q for %s %s", rule.Alert, rule.Expr, rule.For, rule.Labels["severity"], w.expr, w.pending, w.severity)
			}
		}
	}
	for alert := range want {
		t.Errorf("no alert %s", alert)
	}
}

// A dropped audit entry pages: the alert watches the counter the audit
// log counts drops on, under its registered name.
func TestADroppedAuditEntryPages(t *testing.T) {
	desc := auditing.DroppedEntries().Desc().String()
	for _, g := range loadAlertRules(t).Groups {
		for _, r := range g.Rules {
			if r.Alert == "AuditEntryDropped" {
				name := "aiyori_audit_entries_dropped_total"
				if !strings.Contains(r.Expr, name) || !strings.Contains(desc, `"`+name+`"`) || r.Labels["severity"] != "page" {
					t.Errorf("AuditEntryDropped %+v, counter %s", r, desc)
				}
				return
			}
		}
	}
	t.Error("no alert AuditEntryDropped")
}

// The alerts on the jobs, the outbox and the certificates read the gauges
// rho-kit reports (riverqueue, the outbox relay, netutil) by their names.
func TestAlertsReadTheMonitoringGauges(t *testing.T) {
	t.Parallel()
	want := map[string]string{
		"JobsWaiting": riverqueue.OldestDueJobMetric, "JobsDiscarded": riverqueue.DiscardedJobsMetric,
		"OutboxBehind": "outbox_oldest_pending_age_seconds", "CertificateExpiring": netutil.CertificateExpiryMetric,
	}
	for _, g := range loadAlertRules(t).Groups {
		for _, r := range g.Rules {
			if name, ok := want[r.Alert]; ok {
				delete(want, r.Alert)
				if !strings.Contains(r.Expr, name) {
					t.Errorf("%s: %q does not read %s", r.Alert, r.Expr, name)
				}
			}
		}
	}
	for alert := range want {
		t.Errorf("no alert %s", alert)
	}
}

// Failures browsers report, refused ones included, reach the operators as
// a ticket, on the counter clienterrors registers.
func TestReportedClientErrorsAlert(t *testing.T) {
	desc := clienterrors.Counted().WithLabelValues(clienterrors.KindRefused).Desc().String()
	name := "aiyori_client_errors_total"
	for _, g := range loadAlertRules(t).Groups {
		for _, r := range g.Rules {
			if r.Alert == "ClientErrors" {
				if !strings.Contains(r.Expr, name+"[") || !strings.Contains(desc, `"`+name+`"`) || r.Labels["severity"] != "ticket" {
					t.Errorf("ClientErrors %+v, counter %s", r, desc)
				}
				return
			}
		}
	}
	t.Error("no alert ClientErrors")
}
