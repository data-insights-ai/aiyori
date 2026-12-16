// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

// The engine counts the runs it starts and ends and the steps that end,
// and the round measures the runs not ended. The collectors are global,
// so the test reads what changed.
func TestTheEngineCountsItsRuns(t *testing.T) {
	m := workflows.Measures()
	started, succeeded := value(t, m.Started.WithLabelValues("command")), value(t, m.Ended.WithLabelValues("succeeded"))
	posted := value(t, m.Steps.WithLabelValues("post", "succeeded"))
	w := newWorld(t)
	wf := w.create(commandPost)
	w.postOnce(wf.ID)
	if d := value(t, m.Started.WithLabelValues("command")) - started; d != 1 {
		t.Errorf("started %v", d)
	}
	if d := value(t, m.Ended.WithLabelValues("succeeded")) - succeeded; d != 1 {
		t.Errorf("succeeded %v", d)
	}
	if d := value(t, m.Steps.WithLabelValues("post", "succeeded")) - posted; d != 2 {
		t.Errorf("posts %v; want the two steps", d)
	}
}

// Failed runs and the pause they cause are counted.
func TestTheEngineCountsFailuresAndPauses(t *testing.T) {
	m := workflows.Measures()
	failed, paused := value(t, m.Ended.WithLabelValues("failed")), value(t, m.Pauses.WithLabelValues(workflows.PauseFailures))
	w := newWorld(t)
	wf := w.create(fmt.Sprintf(failingStep, w.other))
	for range workflows.FailuresBeforePause {
		w.runOnce(wf.ID)
	}
	if d := value(t, m.Ended.WithLabelValues("failed")) - failed; d != workflows.FailuresBeforePause {
		t.Errorf("failed %v", d)
	}
	if d := value(t, m.Pauses.WithLabelValues(workflows.PauseFailures)) - paused; d != 1 {
		t.Errorf("pauses %v", d)
	}
}

// The round measures the runs not ended and how long the oldest running
// one went unmoved.
func TestTheRoundMeasuresOpenRuns(t *testing.T) {
	m := workflows.Measures()
	w := newWorld(t)
	wf := w.create(commandPost)
	if _, err := w.runs.Start(w.as(w.member), wf.ID, ""); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(time.Minute)
	if err := w.runs.Round(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := value(t, m.Open.WithLabelValues("running")); got != 1 {
		t.Errorf("running %v", got)
	}
	if got := value(t, m.Idle); got != time.Minute.Seconds() {
		t.Errorf("idle %v", got)
	}
	w.work()
	if err := w.runs.Round(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, idle := value(t, m.Open.WithLabelValues("running")), value(t, m.Idle); got != 0 || idle != 0 {
		t.Errorf("after the run: running %v, idle %v", got, idle)
	}
}

// value is a counter's or gauge's value.
func value(t *testing.T, m prometheus.Metric) float64 {
	t.Helper()
	var got dto.Metric
	if err := m.Write(&got); err != nil {
		t.Fatal(err)
	}
	if got.Counter != nil {
		return got.Counter.GetValue()
	}
	return got.Gauge.GetValue()
}

// The alerts read the engine's metrics by their names.
func TestTheWorkflowAlertsReadTheEnginesMetrics(t *testing.T) {
	rules, err := os.ReadFile("../../../../../deploy/compose/prometheus/rules.tmpl.yml")
	if err != nil {
		t.Fatal(err)
	}
	m := workflows.Measures()
	for alert, metric := range map[string]prometheus.Collector{
		"WorkflowRunsStuck": m.Idle, "WorkflowRunsFailing": m.Ended, "WorkflowsPausing": m.Pauses,
	} {
		name := metricName(t, metric)
		if name == "" || !strings.Contains(string(rules), "alert: "+alert) || !strings.Contains(string(rules), name) {
			t.Errorf("rules lack %s on %s", alert, name)
		}
	}
}

// metricName is the name a collector describes.
func metricName(t *testing.T, c prometheus.Collector) string {
	t.Helper()
	descs := make(chan *prometheus.Desc, 1)
	c.Describe(descs)
	d := (<-descs).String()
	_, after, _ := strings.Cut(d, `fqName: "`)
	name, _, _ := strings.Cut(after, `"`)
	return name
}

// failingCounts is a store whose count of the runs not ended fails.
type failingCounts struct{ *workflowstest.Store }

func (failingCounts) OpenRuns(context.Context) (map[workflows.RunState]int, time.Time, error) {
	return nil, time.Time{}, errors.New("the database is slow")
}

// A round whose count of the runs not ended fails still fires the
// schedules that are due, and counts the failure instead of failing.
func TestAFailingCountStopsNoRound(t *testing.T) {
	m := workflows.Measures()
	failed := value(t, m.MeasureFailures)
	w := newWorld(t)
	w.runs = runs.NewService(runs.Ports{
		Store: failingCounts{w.store}, Definitions: w.defs, Chat: w.chat, Accounts: w.accounts, Audit: w.audit,
		Now: func() time.Time { return w.now }, Limits: workflows.RunLimits{PerHour: 120, AtOnce: 10},
	})
	w.create(`{"trigger":{"kind":"schedule","everyMinutes":15},"steps":[{"id":"tick","kind":"post","thread":"none","text":"{{trigger.time}}"}]}`)
	for _, after := range []time.Duration{0, 15 * time.Minute} {
		w.now = w.now.Add(after)
		if err := w.runs.Round(context.Background()); err != nil {
			t.Fatalf("the round: %v", err)
		}
		w.work()
	}
	if posts := w.chat.posted(); len(posts) != 1 {
		t.Errorf("posts %d; want the schedule fired", len(posts))
	}
	if d := value(t, m.MeasureFailures) - failed; d != 2 {
		t.Errorf("counted %v failures; want 2", d)
	}
}
