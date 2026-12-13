// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"bytes"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/bds421/rho-kit/httpx/v2/middleware/metrics"
	"github.com/bds421/rho-kit/httpx/v2/middleware/requestid"
	"github.com/bds421/rho-kit/observability/v2/slo"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/data-insights-ai/aiyori/internal/app/settings"
)

// A request through the API is counted under its operation's pattern, not
// the outer mux's "/", and an MCP tool call under the MCP route, not the
// operation it ran: rho-kit's metrics in front of the routes as its stack
// places them.
func TestRequestsAreLabeledWithTheirOperation(t *testing.T) {
	t.Parallel()
	w := newKeyWorld(t)
	reg := prometheus.NewRegistry()
	handler := metrics.NewHTTPMetrics(metrics.WithRegisterer(reg)).Middleware(
		requestid.WithRequestID(metrics.CaptureRoute(w.app.handler)))
	serve := func(method, path string, body []byte) {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+w.token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
	}
	serve(http.MethodGet, "/api/v1/channels", nil)
	call, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "call_api", "arguments": map[string]any{"operation": "getMe"}}})
	if err != nil {
		t.Fatal(err)
	}
	serve(http.MethodPost, endpointPath(t, "callMcp"), call)

	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	var routes []string
	for _, family := range families {
		if family.GetName() != "http_requests_total" {
			continue
		}
		for _, metric := range family.GetMetric() {
			for _, label := range metric.GetLabel() {
				if label.GetName() == "route" {
					routes = append(routes, label.GetValue())
				}
			}
		}
	}
	slices.Sort(routes)
	if want := []string{"/api/v1/channels", endpointPath(t, "callMcp")}; !slices.Equal(routes, want) {
		t.Errorf("routes %v, want %v", routes, want)
	}
}

// The api's own latency check leaves out the routes that stream a file.
func TestLatencyLeavesOutTheStreamingRoutes(t *testing.T) {
	t.Parallel()
	newRequests := func() (*prometheus.Registry, *prometheus.HistogramVec) {
		reg := prometheus.NewRegistry()
		durations := prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "http_request_duration_seconds",
			Buckets: []float64{settings.LatencyThreshold, 10}}, []string{"method", "route"})
		reg.MustRegister(durations)
		return reg, durations
	}
	breached := func(reg *prometheus.Registry) bool {
		for _, status := range slo.NewChecker(reg, settings.ServiceLevels()...).Evaluate() {
			if status.Name == "api-latency" {
				return status.Breached
			}
		}
		t.Fatal("no latency objective")
		return false
	}
	reg, durations := newRequests()
	for range 100 {
		durations.WithLabelValues("GET", "/api/v1/channels").Observe(0.1)
	}
	for _, route := range settings.StreamingRouteLabels() {
		for range 20 {
			durations.WithLabelValues("GET", route).Observe(5)
		}
	}
	if breached(reg) {
		t.Error("slow transfers breach the latency objective")
	}
	reg, durations = newRequests()
	for range 100 {
		durations.WithLabelValues("GET", "/api/v1/channels").Observe(5)
	}
	if !breached(reg) {
		t.Error("slow ordinary requests do not breach the latency objective")
	}

}

// Prometheus's latency alerts leave out the same routes in every selector.
func TestLatencyAlertsLeaveOutTheStreamingRoutes(t *testing.T) {
	t.Parallel()
	exclusion := `route!~"` + strings.Join(settings.StreamingRouteLabels(), "|") + `"`
	for _, group := range loadAlertRules(t).Groups {
		for _, rule := range group.Rules {
			if rule.Labels["slo"] != "latency" {
				continue
			}
			if selectors, excluded := strings.Count(rule.Expr, `job="api"`), strings.Count(rule.Expr, exclusion); selectors != excluded {
				t.Errorf("%s: %d of %d selectors leave out %s", rule.Alert, excluded, selectors, exclusion)
			}
		}
	}
}
