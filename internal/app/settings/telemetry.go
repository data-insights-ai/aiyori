// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package settings

import (
	"crypto/tls"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	kitslo "github.com/bds421/rho-kit/app/slo/v2"
	kittracing "github.com/bds421/rho-kit/app/tracing/v2"
	kitapp "github.com/bds421/rho-kit/app/v2"
	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/observability/v2/slo"
	"github.com/bds421/rho-kit/observability/v2/tracing"
	"github.com/bds421/rho-kit/security/v2/netutil"

	"github.com/data-insights-ai/aiyori/internal/app/limits"
)

// ServiceName is the binary's name in the telemetry and the logs.
const ServiceName = "aiyori"

// The api's service levels over sloWindow: at most AvailabilityBudget of
// its requests end in a server error, and at most LatencyBudget take
// longer than LatencyThreshold seconds. deploy/compose/prometheus/rules.yml
// alerts when either budget burns too fast; telemetry_test.go keeps both
// on these numbers.
const (
	sloWindow          = 30 * 24 * time.Hour
	AvailabilityBudget = 0.005
	LatencyBudget      = 0.05
	LatencyThreshold   = 0.5
)

const (
	defaultTraceSampleRate = 0.05
	// maxTraceSampleRate is the most rho-kit's tracing module accepts.
	maxTraceSampleRate = 0.1
)

// Telemetry is where a role sends its traces. Metrics need no
// setting: Prometheus scrapes them from the internal port.
type Telemetry struct {
	// endpoint is the OTLP/gRPC collector as host:port; empty sends no
	// traces. The connection is mutual TLS with the workload certificate:
	// the collector is verified against the internal CA under the host
	// name of endpoint (ADR 0004).
	endpoint   string
	sampleRate float64
}

// LoadTelemetry reads where a role sends its traces and how many; a
// malformed value is appended to errs.
func LoadTelemetry(errs *[]error) Telemetry {
	c := Telemetry{endpoint: config.Get("TRACING_ENDPOINT", ""), sampleRate: defaultTraceSampleRate}
	if raw := config.Get("TRACING_SAMPLE_RATE", ""); raw != "" {
		rate, err := strconv.ParseFloat(raw, 64)
		if err != nil || rate <= 0 || rate > maxTraceSampleRate {
			*errs = append(*errs, redact.Safef("TRACING_SAMPLE_RATE must be above 0 and at most %g, got %q", maxTraceSampleRate, raw))
		} else {
			c.sampleRate = rate
		}
	}
	if c.endpoint != "" {
		if err := c.tracing("check", "", "", nil).Validate(); err != nil {
			*errs = append(*errs, redact.WrapSafe("TRACING_ENDPOINT", err))
		}
	}
	return c
}

// tracing is the role's exporter configuration. With certificates the
// exporter presents the workload certificate, read again on every
// handshake, and verifies the collector against the internal CA; nil
// leaves TLS unset, for validating the endpoint alone.
func (c Telemetry) tracing(role, version, environment string, certificates netutil.CertificateSource) tracing.Config {
	var clientTLS *tls.Config
	if certificates != nil {
		clientTLS = netutil.ReloadingClientTLS(certificates)
		clientTLS.ServerName, _, _ = net.SplitHostPort(c.endpoint)
	}
	return tracing.Config{
		ServiceName:    ServiceName + "-" + role,
		ServiceVersion: version,
		Environment:    environment,
		Endpoint:       c.endpoint,
		SampleRate:     c.sampleRate,
		TLS:            clientTLS,
	}
}

// With adds tracing to a role's builder when an endpoint is set. rho-kit's
// HTTP stack and HTTP client then trace each request; without it they
// record nothing.
func (c Telemetry) With(b *kitapp.Builder, role, version string, base kitapp.BaseConfig, certificates netutil.CertificateSource) *kitapp.Builder {
	if c.endpoint == "" {
		return b
	}
	return b.With(kittracing.Module(c.tracing(role, version, base.Environment, certificates)))
}

// ServiceLevels are the api's objectives as rho-kit's checker evaluates
// them on the process's own counters since it started: a breach marks
// /ready degraded (never unready) and shows on the internal port's /slo.
// The windowed view is Prometheus's (rules.yml).
//
// Latency leaves out the routes that stream a file (limits/timeouts.go): their
// Duration is the client's. The route label holds the path without the
// method, so another method on such a path is left out too.
func ServiceLevels() []slo.SLO {
	latency := slo.LatencySLO("api-latency", 1-LatencyBudget, LatencyThreshold, sloWindow)
	for _, route := range StreamingRouteLabels() {
		latency.LatencyExclude = append(latency.LatencyExclude, slo.LabelFilter{Name: "route", Pattern: route})
	}
	return []slo.SLO{
		slo.ErrorRateSLO("api-availability", AvailabilityBudget, sloWindow),
		latency,
	}
}

// StreamingRouteLabels are the route labels rho-kit's metrics give the
// streaming routes: their patterns without the method.
func StreamingRouteLabels() []string {
	var labels []string
	for _, pattern := range slices.Concat(limits.UploadRoutes, limits.DownloadRoutes, limits.UnpacedPatterns()) {
		_, path, _ := strings.Cut(pattern, " ")
		labels = append(labels, path)
	}
	return labels
}

// SLOModule is rho-kit's SLO checker for the api.
func SLOModule() kitapp.Module {
	return kitslo.Module(ServiceLevels()...)
}
