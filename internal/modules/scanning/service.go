// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scanning

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/data/v2/ratelimit/gcra"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat/files"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Audit records the changes of the settings; the audit log satisfies it.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Ports are what the service works on.
type Ports struct {
	Store   Store
	Scanner Scanner
	Audit   Audit
	// Logger gets one line per scan: the file's size, the time the
	// scanner took and the outcome, never the file's name or bytes.
	Logger *slog.Logger
	// On says whether the module's switch is on (module.Core.On); while it
	// is off no file goes out and each waits (ErrUnavailable). Nil is on.
	On func() bool
	// Demo refuses icap on a demo instance (DEMO_MODE): a visitor's files
	// stay on the server.
	Demo bool
	// Progress counts the files still to check; nil reports none.
	Progress Progress
	// People names the admins (files.Scanner.Admins).
	People People
	// Pacer builds the pacer of the check of stored files at perMinute: in
	// the api rho-kit's GCRA in Redis, so the pace holds for the whole
	// workspace across replicas; nil is rho-kit's in-memory GCRA on Now,
	// for tests.
	Pacer func(perMinute int) Pacer
	// Timeout is SCANNING_TIMEOUT: how long one file's try may take, its
	// read from storage included (files.ScanPolicy.Timeout).
	Timeout time.Duration
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// maxURL bounds the scanner's address.
const maxURL = 500

// Service is what the module does; Settings and Update act for the
// caller in the context (identity.PrincipalFrom), ScanPolicy and Scan for
// chat's files (files.Scanner).
type Service struct {
	p Ports
	// pacers are the pacers of the check of stored files by pace; an
	// admin changes it rarely.
	mu     sync.Mutex
	pacers map[int]Pacer
}

var _ files.Scanner = (*Service)(nil)

// NewService builds the service.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Logger == nil {
		p.Logger = slog.New(slog.DiscardHandler)
	}
	if p.On == nil {
		p.On = func() bool { return true }
	}
	if p.Pacer == nil {
		now := p.Now
		p.Pacer = func(perMinute int) Pacer {
			return gcra.New(time.Minute, perMinute, gcra.WithClock(now), gcra.WithoutSweeper())
		}
	}
	return &Service{p: p, pacers: map[int]Pacer{}}
}

// Settings tells everyone signed in whether uploads are scanned, by which
// host, and which files are; an admin gets the whole configuration.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Settings{}, err
	}
	c, err := s.config(ctx)
	if err != nil {
		return Settings{}, err
	}
	out := Settings{Mode: c.Mode, Host: hostOf(c.URL), MaxSize: c.MaxSize, OverLimit: c.OverLimit}
	if p.ActsAsAdmin() {
		out.Full, out.URL, out.Unreachable, out.ReleaseAfter, out.BackfillPerMinute = true, c.URL, c.Unreachable, c.ReleaseAfter, c.BackfillPerMinute
		if s.p.Progress != nil && c.Mode == ModeICAP {
			if out.BackfillWaiting, err = s.p.Progress.BackfillWaiting(ctx); err != nil {
				return Settings{}, err
			}
		}
	}
	return out, nil
}

// hostOf is the host name of a stored address, empty without one.
func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// config is the stored configuration, or a new workspace's.
func (s *Service) config(ctx context.Context) (Config, error) {
	c, err := s.p.Store.Config(ctx)
	if errors.Is(err, ErrNotFound) {
		return Defaults(), nil
	}
	return c, err
}

// Update changes the settings for an admin; icap needs an address.
func (s *Service) Update(ctx context.Context, ch Change) (Settings, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Settings{}, err
	}
	if !p.ActsAsAdmin() {
		return Settings{}, ErrForbidden
	}
	c, err := s.config(ctx)
	if err != nil {
		return Settings{}, err
	}
	fields, err := apply(&c, ch)
	if err != nil {
		return Settings{}, err
	}
	if c.Mode == ModeICAP {
		if s.p.Demo {
			return Settings{}, fmt.Errorf("%w: a demo instance sends no file out", ErrForbidden)
		}
		if c.URL == "" {
			return Settings{}, fmt.Errorf("%w: mode: icap needs a url", ErrInvalidInput)
		}
	}
	c.UpdatedBy, c.UpdatedAt = p.UserID, s.p.Now()
	if err := s.p.Store.Save(ctx, c); err != nil {
		return Settings{}, err
	}
	if s.p.Audit != nil {
		s.p.Audit.Record(ctx, audit.Entry{Action: audit.ScanningSettingsUpdated, Target: "scanning-settings", Actor: p.UserID, KeyID: p.KeyID,
			Details: map[string]string{"fields": strings.Join(fields, ","), "mode": string(c.Mode)}})
	}
	return s.Settings(ctx)
}

// apply sets the fields ch names and returns their names.
func apply(c *Config, ch Change) ([]string, error) {
	var fields []string
	if ch.URL != nil {
		u, err := scannerURL(*ch.URL)
		if err != nil {
			return nil, err
		}
		c.URL = u
		fields = append(fields, "url")
	}
	if ch.MaxSize != nil {
		if *ch.MaxSize < MinMaxSize || *ch.MaxSize > MaxMaxSize {
			return nil, fmt.Errorf("%w: maxSize: %d to %d bytes", ErrInvalidInput, MinMaxSize, MaxMaxSize)
		}
		c.MaxSize = *ch.MaxSize
		fields = append(fields, "maxSize")
	}
	if ch.OverLimit != nil {
		if *ch.OverLimit != OverLimitStore && *ch.OverLimit != OverLimitRefuse {
			return nil, fmt.Errorf("%w: overLimit: store or refuse", ErrInvalidInput)
		}
		c.OverLimit = *ch.OverLimit
		fields = append(fields, "overLimit")
	}
	more, err := applyFallback(c, ch)
	return append(fields, more...), err
}

// applyFallback sets what happens while the scanner cannot be reached,
// and the mode, which comes last so that icap is checked on the whole
// change.
func applyFallback(c *Config, ch Change) ([]string, error) {
	var fields []string
	if ch.Unreachable != nil {
		if *ch.Unreachable != UnreachableHold && *ch.Unreachable != UnreachableRelease {
			return nil, fmt.Errorf("%w: unreachable: hold or release", ErrInvalidInput)
		}
		c.Unreachable = *ch.Unreachable
		fields = append(fields, "unreachable")
	}
	if ch.ReleaseAfter != nil {
		if *ch.ReleaseAfter < MinReleaseAfter || *ch.ReleaseAfter > MaxReleaseAfter {
			return nil, fmt.Errorf("%w: releaseAfterMinutes: %d to %d", ErrInvalidInput, int(MinReleaseAfter.Minutes()), int(MaxReleaseAfter.Minutes()))
		}
		c.ReleaseAfter = *ch.ReleaseAfter
		fields = append(fields, "releaseAfterMinutes")
	}
	if ch.BackfillPerMinute != nil {
		if *ch.BackfillPerMinute < MinBackfillPerMinute || *ch.BackfillPerMinute > MaxBackfillPerMinute {
			return nil, fmt.Errorf("%w: backfillPerMinute: %d to %d", ErrInvalidInput, MinBackfillPerMinute, MaxBackfillPerMinute)
		}
		c.BackfillPerMinute = *ch.BackfillPerMinute
		fields = append(fields, "backfillPerMinute")
	}
	if ch.Mode != nil {
		if *ch.Mode != ModeOff && *ch.Mode != ModeICAP {
			return nil, fmt.Errorf("%w: mode: off or icap", ErrInvalidInput)
		}
		c.Mode = *ch.Mode
		fields = append(fields, "mode")
	}
	return fields, nil
}

// scannerURL checks an ICAP address: icap or icaps with a host, a port
// that is a port, a service path, no user, query or fragment. Whether it
// may be reached is the egress guard's to say at each connection
// (docs/adr/0013-egress.md): icap without TLS only to a listed host.
func scannerURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	bad := err != nil || len(raw) > maxURL || (u.Scheme != "icap" && u.Scheme != "icaps") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Trim(u.Path, "/") == ""
	if bad || !validPort(u.Port()) {
		return "", fmt.Errorf("%w: url: icap://host[:port]/service or icaps://, without user, query or fragment", ErrInvalidInput)
	}
	return raw, nil
}

// ScanPolicy implements files.Scanner: the admin's choices as chat's files
// apply them. A switched-off module keeps the policy, so uploads still
// wait for the scanner instead of slipping through unchecked.
func (s *Service) ScanPolicy(ctx context.Context) (files.ScanPolicy, error) {
	c, err := s.config(ctx)
	if err != nil {
		return files.ScanPolicy{}, err
	}
	if c.Mode != ModeICAP || s.p.Demo {
		return files.ScanPolicy{}, nil
	}
	policy := files.ScanPolicy{On: true, MaxSize: c.MaxSize, RefuseLarger: c.OverLimit == OverLimitRefuse, Timeout: s.p.Timeout}
	if c.Unreachable == UnreachableRelease {
		policy.ReleaseAfter = c.ReleaseAfter
	}
	return policy, nil
}

// Scan implements files.Scanner: the file to the scanner of the settings,
// unless the module is switched off. One line of log per scan, without
// the file's name.
func (s *Service) Scan(ctx context.Context, f files.ScanFile) (files.Verdict, error) {
	if !s.p.On() {
		return files.Verdict{}, fmt.Errorf("%w: switched off", ErrUnavailable)
	}
	c, err := s.config(ctx)
	if err != nil {
		return files.Verdict{}, err
	}
	if c.Mode != ModeICAP || c.URL == "" {
		return files.Verdict{}, fmt.Errorf("%w: scanning is off", ErrUnavailable)
	}
	start := s.p.Now()
	v, err := s.p.Scanner.Scan(ctx, c.URL, f)
	took := s.p.Now().Sub(start)
	if err != nil {
		s.p.Logger.WarnContext(ctx, "scanning: the scanner failed", slog.String("attachment", f.ID.String()), slog.Int64("bytes", f.Size),
			slog.Duration("took", took), slog.Any("error", err))
		return files.Verdict{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	s.p.Logger.InfoContext(ctx, "scanning: scanned", slog.String("attachment", f.ID.String()), slog.Int64("bytes", f.Size),
		slog.Duration("took", took), slog.Bool("infected", v.Infected))
	return v, nil
}

// Admins implements files.Scanner: the workspace's admins, who hear of
// stored files the scanner blocked.
func (s *Service) Admins(ctx context.Context) ([]uuid.UUID, error) {
	if s.p.People == nil {
		return nil, nil
	}
	return s.p.People.AdminIDs(ctx)
}

// Pace implements files.Scanner: whether one more stored file may go to
// the scanner now, at the admin's pace for the workspace.
func (s *Service) Pace(ctx context.Context) (bool, error) {
	c, err := s.config(ctx)
	if err != nil || c.Mode != ModeICAP || c.BackfillPerMinute < MinBackfillPerMinute {
		return false, err
	}
	s.mu.Lock()
	p, ok := s.pacers[c.BackfillPerMinute]
	if !ok {
		p = s.p.Pacer(c.BackfillPerMinute)
		s.pacers[c.BackfillPerMinute] = p
	}
	s.mu.Unlock()
	allowed, _, err := p.Allow(ctx, paceKey(c.BackfillPerMinute))
	return allowed, err
}

// paceKey is the pace's key: one per pace, so a changed pace starts anew.
func paceKey(perMinute int) string { return "scanning-backfill:" + strconv.Itoa(perMinute) }

// validPort reports whether an address's port, empty for the default,
// is a port.
func validPort(raw string) bool {
	if raw == "" {
		return true
	}
	port, err := strconv.Atoi(raw)
	return err == nil && port >= 1 && port <= 65535
}
