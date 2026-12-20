// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"github.com/bds421/rho-kit/observability/v2/promutil"
	"github.com/prometheus/client_golang/prometheus"
)

// Metrics are the engine's measures (docs/explanation/workflows.md, "Audit and
// observability"). deploy/compose/prometheus's rules alert on runs that
// fail (WorkflowRunsFailing), runs that stay stuck (WorkflowRunsStuck)
// and many pauses (WorkflowsPausing); the workflows River queue has the
// jobs' alerts (JobsWaiting). Labels are closed sets that start at 0.
type Metrics struct {
	// Started counts runs that started, by trigger kind.
	Started *prometheus.CounterVec
	// Ended counts runs that ended, by state; skipped ones never started.
	Ended *prometheus.CounterVec
	// Steps counts steps that ended, by kind and state.
	Steps *prometheus.CounterVec
	// StepSeconds is how long steps took, by kind.
	StepSeconds *prometheus.HistogramVec
	// Pauses counts workflows the engine paused, by reason.
	Pauses *prometheus.CounterVec
	// Open is the runs not ended, by state, as the last round counted.
	Open *prometheus.GaugeVec
	// Idle is how long the oldest running run went unmoved, as the last
	// round saw it; the round enqueues such a run again after 15 minutes.
	Idle prometheus.Gauge
	// MeasureFailures counts rounds that could not count the runs not
	// ended; Open and Idle then keep their last values.
	MeasureFailures prometheus.Counter
}

// Measures returns the engine's metrics, registered once.
func Measures() Metrics {
	reg := prometheus.DefaultRegisterer
	m := Metrics{
		Started: promutil.MustRegisterOrGet(reg, prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "aiyori_workflow_runs_started_total", Help: "Workflow runs that started, by trigger kind.",
		}, []string{"trigger"})),
		Ended: promutil.MustRegisterOrGet(reg, prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "aiyori_workflow_runs_ended_total", Help: "Workflow runs that ended, by state: succeeded, failed, canceled or skipped.",
		}, []string{"state"})),
		Steps: promutil.MustRegisterOrGet(reg, prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "aiyori_workflow_steps_total", Help: "Workflow steps that ended, by kind and state: succeeded, failed or skipped.",
		}, []string{"kind", "state"})),
		StepSeconds: promutil.MustRegisterOrGet(reg, prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "aiyori_workflow_step_seconds", Help: "How long workflow steps took, by kind.",
			Buckets: []float64{0.1, 0.5, 1, 5, 15, 60, 300},
		}, []string{"kind"})),
		Pauses: promutil.MustRegisterOrGet(reg, prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "aiyori_workflow_pauses_total",
			Help: "Workflows the engine paused, by reason: failures, ownerLost, placeLost, accountLost, assistantLost, assistantLimit or stepNotAllowed.",
		}, []string{"reason"})),
		Open: promutil.MustRegisterOrGet(reg, prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "aiyori_workflow_runs_open", Help: "Workflow runs not ended, by state: queued, running or waiting.",
		}, []string{"state"})),
		Idle: promutil.MustRegisterOrGet(reg, prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "aiyori_workflow_run_idle_seconds", Help: "How long the oldest running workflow run went unmoved; 0 when none runs.",
		})),
		MeasureFailures: promutil.MustRegisterOrGet(reg, prometheus.NewCounter(prometheus.CounterOpts{
			Name: "aiyori_workflow_measure_failures_total", Help: "Rounds that could not count the workflow runs not ended; the gauges keep their last values.",
		})),
	}
	for _, st := range []RunState{RunSucceeded, RunFailed, RunCanceled, RunSkipped} {
		m.Ended.WithLabelValues(string(st))
	}
	for _, reason := range []string{PauseFailures, ErrorOwnerLost, ErrorPlaceLost, ErrorAccountLost} {
		m.Pauses.WithLabelValues(reason)
	}
	for _, st := range []RunState{RunQueued, RunRunning, RunWaiting} {
		m.Open.WithLabelValues(string(st))
	}
	return m
}
