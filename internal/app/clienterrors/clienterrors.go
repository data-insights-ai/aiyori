// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package clienterrors takes the failures the web app reports from a
// signed-in person's browser (uncaught errors, unhandled rejections,
// caught boundaries), so operators learn of a crash in the browser
// without anyone telling them: it limits them, scrubs them of content and
// identifiers, counts them in aiyori_client_errors_total (ClientErrors in
// deploy/compose/prometheus/rules.tmpl.yml) and logs each failure once
// every RepeatWindow.
package clienterrors

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/bds421/rho-kit/observability/v2/promutil"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// The limits of the reports, per minute (the contract states them): a
// page that fails in a loop reports at most PerCallerRate a minute per
// session, and everyone together AllRate, so neither one session nor many
// fill the log. A failure that breaks every page reaches the operators
// through the counter of the refused ones too.
const (
	PerCallerLimiter = "client-error-reports"
	PerCallerRate    = 30
	AllLimiter       = "client-error-reports-all"
	AllRate          = 60
	Window           = time.Minute
	// allKey is the one key of AllLimiter.
	allKey = "all"
)

// RepeatWindow is how long a failure (its kind, name and scrubbed
// message) is logged once and its repeats only counted; at most
// maxFingerprints failures are remembered, past which a new one is only
// counted until the window ends. Each api replica remembers its own.
const (
	RepeatWindow    = 10 * time.Minute
	maxFingerprints = 1000
)

// Kinds of a report (the contract's ClientError kinds), and KindRefused
// for a report over a limit.
const (
	KindError     = "error"
	KindRejection = "rejection"
	KindBoundary  = "boundary"
	KindRefused   = "refused"
)

// Errors of Report.
var (
	// ErrTooMany is a report past its session's or everyone's limit.
	ErrTooMany = errors.New("too many client error reports; try again shortly")
	// ErrLimiterDown is a report the limiter could not judge.
	ErrLimiterDown = errors.New("rate limit unavailable")
)

// Limiter is a keyed limiter of rho-kit, the port this package counts in.
type Limiter interface {
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}

// Limits are the limiters serve registered; one left nil counts nothing.
type Limits struct {
	PerCaller, All Limiter
}

// Report is a failure a client reports, as it sent it.
type Report struct {
	Kind, Name, Message, Stack, Source, Page, Release, RequestID string
	Line, Column                                                 int
}

// Service takes the reports.
type Service struct {
	logger  *slog.Logger
	limits  Limits
	counted *prometheus.CounterVec
	now     func() time.Time

	mu sync.Mutex
	// logged is when each failure was last logged.
	logged map[string]time.Time
}

// New is the service, logging to logger and counting on the default
// registry the internal port serves to Prometheus.
func New(logger *slog.Logger, limits Limits) *Service {
	return &Service{logger: logger, limits: limits, counted: Counted(), now: time.Now, logged: map[string]time.Time{}}
}

// Counted counts the reports taken by kind, and those refused.
func Counted() *prometheus.CounterVec {
	return promutil.MustRegisterOrGet(prometheus.DefaultRegisterer, prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "aiyori_client_errors_total",
		Help: "Failures the web app reported (error, rejection, boundary), and reports refused over a limit (refused).",
	}, []string{"kind"}))
}

// Report takes a failure the web app reported from a browser session:
// limited, scrubbed, counted, and logged at warn without who sent it,
// unless the same failure was logged within RepeatWindow.
func (s *Service) Report(ctx context.Context, r Report) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || p.ViaKey() {
		return identity.ErrUnauthenticated
	}
	if err := s.allow(ctx, p.SessionID.String()); err != nil {
		if errors.Is(err, ErrTooMany) {
			s.counted.WithLabelValues(KindRefused).Inc()
		}
		return err
	}
	s.counted.WithLabelValues(r.Kind).Inc()
	name, message := Text(r.Name, maxName), Text(r.Message, maxMessage)
	if !s.firstIn(r.Kind + "\x00" + name + "\x00" + message) {
		return nil
	}
	s.logger.LogAttrs(ctx, slog.LevelWarn, "client error",
		slog.String("kind", r.Kind), slog.String("name", name), slog.String("message", message),
		slog.String("stack", Stack(r.Stack)),
		slog.String("source", URL(r.Source)),
		slog.Int("line", r.Line), slog.Int("column", r.Column),
		slog.String("page", URL(r.Page)),
		slog.String("release", Text(r.Release, maxName)),
		slog.String("failed_request_id", Token(r.RequestID)))
	return nil
}

// firstIn reports whether the failure is to be logged: not logged within
// RepeatWindow, and either remembered already or with room to remember
// it once the expired ones are forgotten.
func (s *Service) firstIn(fingerprint string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if last, ok := s.logged[fingerprint]; ok && now.Sub(last) < RepeatWindow {
		return false
	}
	if len(s.logged) >= maxFingerprints {
		for f, last := range s.logged {
			if now.Sub(last) >= RepeatWindow {
				delete(s.logged, f)
			}
		}
	}
	if _, ok := s.logged[fingerprint]; !ok && len(s.logged) >= maxFingerprints {
		return false
	}
	s.logged[fingerprint] = now
	return true
}

// allow counts a report against its session and against everyone.
func (s *Service) allow(ctx context.Context, session string) error {
	if err := take(ctx, s.limits.PerCaller, session); err != nil {
		return err
	}
	return take(ctx, s.limits.All, allKey)
}

func take(ctx context.Context, l Limiter, key string) error {
	if l == nil {
		return nil
	}
	allowed, _, err := l.Allow(ctx, key)
	switch {
	case err != nil:
		return fmt.Errorf("%w: %w", ErrLimiterDown, err)
	case !allowed:
		return ErrTooMany
	}
	return nil
}

// Status maps the package's errors to an HTTP status.
func Status(err error) (int, bool) {
	switch {
	case errors.Is(err, ErrTooMany):
		return http.StatusTooManyRequests, true
	case errors.Is(err, ErrLimiterDown):
		return http.StatusServiceUnavailable, true
	}
	return 0, false
}

// Detail reports whether err's text may go to the client: the limit's.
func Detail(err error) bool { return errors.Is(err, ErrTooMany) }
