// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package settings

import (
	"crypto/tls"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/pki"

	"github.com/bds421/rho-kit/observability/v2/slo"
	"github.com/bds421/rho-kit/security/v2/netutil"
	"github.com/prometheus/client_golang/prometheus"
)

func TestTelemetryIsOffWithoutAnEndpoint(t *testing.T) {
	t.Setenv("TRACING_ENDPOINT", "")
	t.Setenv("TRACING_SAMPLE_RATE", "")
	var errs []error
	c := LoadTelemetry(&errs)
	if len(errs) > 0 || c.endpoint != "" || c.sampleRate != defaultTraceSampleRate {
		t.Fatalf("got %+v, %v; want no endpoint at the default rate", c, errs)
	}
}

func TestTelemetryRefusesWhatTheKitWouldNotRun(t *testing.T) {
	for name, env := range map[string][2]string{
		"rate above the kit's limit": {"collector.example.org:4317", "0.5"},
		"rate zero":                  {"collector.example.org:4317", "0"},
		"rate not a number":          {"collector.example.org:4317", "often"},
		"endpoint as a URL":          {"https://collector.example.org:4317/v1", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TRACING_ENDPOINT", env[0])
			t.Setenv("TRACING_SAMPLE_RATE", env[1])
			var errs []error
			LoadTelemetry(&errs)
			if len(errs) == 0 {
				t.Fatal("accepted")
			}
		})
	}
}

// The exporter presents the workload certificate, read again on every
// handshake, and verifies the collector against the internal CA under the
// endpoint's host name (ADR 0004).
func TestTelemetryTakesAnEndpointAndARate(t *testing.T) {
	t.Setenv("TRACING_ENDPOINT", "collector:4317")
	t.Setenv("TRACING_SAMPLE_RATE", "0.1")
	var errs []error
	c := LoadTelemetry(&errs)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	got := c.tracing("api", "v1.2.3", "production", pki.StaticSource{Cert: tls.Certificate{Certificate: [][]byte{{1}}}})
	if got.Endpoint != "collector:4317" || got.SampleRate != 0.1 || got.ServiceName != "aiyori-api" || got.ServiceVersion != "v1.2.3" {
		t.Fatalf("tracing config %+v", got)
	}
	if got.TLS == nil || got.TLS.ServerName != "collector" || !netutil.IsReloadingClientTLS(got.TLS) {
		t.Fatalf("exporter TLS %+v, want the workload's reloading client TLS for collector", got.TLS)
	}
	presented, err := got.TLS.GetClientCertificate(&tls.CertificateRequestInfo{})
	if err != nil || presented.Certificate[0][0] != 1 {
		t.Fatalf("presents %v, %v; want the workload certificate", presented, err)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("rho-kit refuses the exporter's configuration: %v", err)
	}
}

// The availability objective counts server errors by the status label the
// kit's HTTP metrics write, and only those.
func TestAvailabilityObjectiveCountsServerErrors(t *testing.T) {
	for _, tc := range []struct {
		serverErrors, clientErrors int
		breached                   bool
	}{
		{serverErrors: 4, clientErrors: 100, breached: false},
		{serverErrors: 6, clientErrors: 0, breached: true},
	} {
		reg := prometheus.NewRegistry()
		requests := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "http_requests_total"}, []string{"method", "route", "status"})
		reg.MustRegister(requests)
		requests.WithLabelValues("GET", "/", "200").Add(float64(1000 - tc.serverErrors - tc.clientErrors))
		requests.WithLabelValues("GET", "/", "404").Add(float64(tc.clientErrors))
		requests.WithLabelValues("GET", "/", "503").Add(float64(tc.serverErrors))
		for _, status := range slo.NewChecker(reg, ServiceLevels()...).Evaluate() {
			if status.Name == "api-availability" && status.Breached != tc.breached {
				t.Errorf("%d server errors in 1000: breached %v, want %v", tc.serverErrors, status.Breached, tc.breached)
			}
		}
	}
}
