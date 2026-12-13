// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package clienterrors

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// counting admits each key up to max times.
type counting struct {
	max  int
	seen map[string]int
	err  error
}

func (c *counting) Allow(_ context.Context, key string) (bool, time.Duration, error) {
	if c.err != nil {
		return false, 0, c.err
	}
	c.seen[key]++
	return c.seen[key] <= c.max, time.Second, nil
}

func newCounting(maxCount int) *counting { return &counting{max: maxCount, seen: map[string]int{}} }

// session is a context of a new browser session.
func session() context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.New(), SessionID: uuid.New()})
}

func TestReportIsCountedAndLoggedWithoutContent(t *testing.T) {
	var log bytes.Buffer
	s := New(slog.New(slog.NewJSONHandler(&log, nil)), Limits{})
	before := counted(t, KindBoundary)

	err := s.Report(session(), Report{
		Kind: KindBoundary, Name: "TypeError", Message: `"secret text" is not valid JSON`,
		Page: "/channels/4f1c2a9e-0b7d-4c1e-9a55-2d3e4f5a6b7c?q=x", RequestID: "abc-123",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := counted(t, KindBoundary) - before; got != 1 {
		t.Errorf("counted %v boundary reports, want 1", got)
	}
	line := log.String()
	if strings.Contains(line, "secret") || strings.Contains(line, "4f1c2a9e") || strings.Contains(line, "q=x") {
		t.Errorf("the log keeps content: %s", line)
	}
	if !strings.Contains(line, `"failed_request_id":"abc-123"`) || !strings.Contains(line, `"page":"/channels/{id}"`) {
		t.Errorf("the log lacks the request id or the page: %s", line)
	}
}

// A failure that repeats is logged once every RepeatWindow and counted
// every time, so a flood of the same report cannot push the log out.
func TestARepeatedFailureIsLoggedOncePerWindow(t *testing.T) {
	var log bytes.Buffer
	s := New(slog.New(slog.NewJSONHandler(&log, nil)), Limits{})
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	before := counted(t, KindRejection)
	report := Report{Kind: KindRejection, Name: "Error", Message: "lost 4f1c2a9e-0b7d-4c1e-9a55-2d3e4f5a6b7c"}
	sameScrubbed := Report{Kind: KindRejection, Name: "Error", Message: "lost 0b7d4f1c-0b7d-4c1e-9a55-2d3e4f5a6b7c"}

	for _, r := range []Report{report, sameScrubbed, report} {
		err := s.Report(session(), r)
		if err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(RepeatWindow)
	err := s.Report(session(), report)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(log.String(), "\n"); lines != 2 {
		t.Errorf("logged %d lines, want the first and the one after the window:\n%s", lines, log.String())
	}
	if got := counted(t, KindRejection) - before; got != 4 {
		t.Errorf("counted %v, want every report", got)
	}
}

func TestOnlyABrowserSessionReports(t *testing.T) {
	s := New(slog.New(slog.DiscardHandler), Limits{})
	key := identity.WithPrincipal(context.Background(), identity.Principal{UserID: uuid.New(), KeyID: uuid.New()})
	for name, ctx := range map[string]context.Context{"no caller": context.Background(), "a key": key} {
		err := s.Report(ctx, Report{Kind: KindError})
		if !errors.Is(err, identity.ErrUnauthenticated) {
			t.Errorf("%s: %v, want ErrUnauthenticated", name, err)
		}
	}
}

func TestReportsAreLimitedPerSessionAndForEveryoneAndTheRefusedCounted(t *testing.T) {
	perCaller, all := newCounting(2), newCounting(3)
	s := New(slog.New(slog.DiscardHandler), Limits{PerCaller: perCaller, All: all})
	refused := counted(t, KindRefused)
	one, other := session(), session()

	for range 2 {
		err := s.Report(one, Report{Kind: KindError})
		if err != nil {
			t.Fatal(err)
		}
	}
	err := s.Report(one, Report{Kind: KindError})
	if !errors.Is(err, ErrTooMany) {
		t.Errorf("the session's third report: %v, want ErrTooMany", err)
	}
	err = s.Report(other, Report{Kind: KindError})
	if err != nil {
		t.Errorf("another session: %v", err)
	}
	err = s.Report(other, Report{Kind: KindError})
	if !errors.Is(err, ErrTooMany) {
		t.Errorf("past everyone's limit: %v, want ErrTooMany", err)
	}
	if status, _ := Status(err); status != 429 {
		t.Errorf("status %d, want 429", status)
	}
	if got := counted(t, KindRefused) - refused; got != 2 {
		t.Errorf("counted %v refused, want 2", got)
	}
}

func TestALimiterThatCannotAnswerRefuses(t *testing.T) {
	s := New(slog.New(slog.DiscardHandler), Limits{PerCaller: &counting{err: errors.New("down")}})
	err := s.Report(session(), Report{Kind: KindError})
	if status, _ := Status(err); status != 503 {
		t.Errorf("status %d, want 503", status)
	}
}

// counted is the reports of kind counted so far, as Prometheus reads them.
func counted(t *testing.T, kind string) float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range families {
		if f.GetName() != "aiyori_client_errors_total" {
			continue
		}
		for _, m := range f.GetMetric() {
			if m.GetLabel()[0].GetValue() == kind {
				return m.GetCounter().GetValue()
			}
		}
	}
	return 0
}
