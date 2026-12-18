// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package switches are the kill switches of the feature modules and of
// the parts of their outside work they declare (module.Module.Switches):
// an admin switches one off at runtime, without a restart, when it
// misbehaves (a webhook flood, a broken connector, a model provider's
// incident). Every switch is on until switched off; a module that is
// always on (module.Module.AlwaysOn) has none. The state lives in the
// database; each api and work process holds it in a Set, which reads it
// again whenever a change commits (Listen) and every few minutes besides
// (Keep), and SWITCHED_OFF holds switches off on a process whatever the
// database says, for an operator who cannot reach the web app. A
// switched-off module's operations are refused (Middleware, Endpoint),
// its queues paused (Queues), its periodic tasks held back (HoldBack),
// its background tasks stopped (module.Core) and its slash commands,
// assistant tools and MCP tools not offered; a part is asked for by its
// module (module.Core.On).
package switches

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bds421/rho-kit/core/v2/redact"
	kitoutbox "github.com/bds421/rho-kit/infra/outbox/postgres/v2"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/resilience/v2/retry"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// ErrOff is a request to a module an admin or the operator switched off:
// 503 with problem type switched-off.
var ErrOff = errors.New("switched off by an admin")

// ErrUnknown is a switch no module declares: 404.
var ErrUnknown = errors.New("no such switch")

// ErrAlwaysOn is a module that may not be switched off: 409.
var ErrAlwaysOn = errors.New("always on: switching it off would lose what it keeps")

// DefaultReread is how often a process reads the switches again when no
// change told it to: the net under a notification it missed.
const DefaultReread = 5 * time.Minute

// OffWait is how long a refused caller (Retry-After) or a periodic task's
// run of a switched-off module waits before it asks again.
const OffWait = time.Minute

// Names are the switches of the modules in list order: each module, then
// its parts; none of a module that is always on.
func Names(list []module.Module) []string {
	var out []string
	for _, m := range list {
		if m.AlwaysOn {
			continue
		}
		out = append(out, m.Name)
		for _, part := range m.Switches {
			out = append(out, module.Part(m.Name, part))
		}
	}
	return out
}

// moduleOf is the module of a part's switch, or name itself for a module's.
func moduleOf(name string) string {
	m, _, _ := strings.Cut(name, ".")
	return m
}

// Set is what one process knows of the switches: those off in the
// database, as last read, and those SWITCHED_OFF forces off here. It
// implements module.Switches.
type Set struct {
	pool     *pgxbackend.Pool
	known    []string
	alwaysOn []string
	forced   map[string]bool
	logger   *slog.Logger
	// wake asks Keep to read again (Listen).
	wake chan struct{}

	mu      sync.Mutex
	off     map[string]bool
	ignored map[string]bool
	changed chan struct{}
}

// NewSet is the switches of list's modules on pool, with forced held off
// on this process. A forced name no module declares, or one of a module
// that is always on, is an error, so a typo in SWITCHED_OFF does not
// leave on what the operator meant to stop. It reads nothing until
// Reload.
func NewSet(pool *pgxbackend.Pool, list []module.Module, forced []string, logger *slog.Logger) (*Set, error) {
	s := &Set{
		pool: pool, known: Names(list), forced: map[string]bool{}, logger: logger,
		wake: make(chan struct{}, 1), off: map[string]bool{}, ignored: map[string]bool{}, changed: make(chan struct{}),
	}
	for _, m := range list {
		if m.AlwaysOn {
			s.alwaysOn = append(s.alwaysOn, m.Name)
		}
	}
	var errs []error
	for _, name := range forced {
		if err := s.check(name); err != nil {
			errs = append(errs, redact.WrapSafe("SWITCHED_OFF", err))
		}
		s.forced[name] = true
	}
	return s, errors.Join(errs...)
}

// check refuses a name that is no switch.
func (s *Set) check(name string) error {
	switch {
	case slices.Contains(s.alwaysOn, moduleOf(name)):
		return fmt.Errorf("%s is %w", name, ErrAlwaysOn)
	case !slices.Contains(s.known, name):
		return fmt.Errorf("%w: %s", ErrUnknown, name)
	}
	return nil
}

// On implements module.Switches: a module is on unless switched or forced
// off, a part only while its module is on too. A name that is no switch
// (one no module declares, or of a module that is always on) is on.
func (s *Set) On(name string) bool {
	if s.check(name) != nil {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	held := func(n string) bool { return s.off[n] || s.forced[n] }
	return !held(name) && !held(moduleOf(name))
}

// Stored says whether the database has module on, whatever SWITCHED_OFF
// holds off here: what every process agrees on, so what pauses queues
// that every process shares (Queues).
func (s *Set) Stored(module string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.off[module]
}

// Changed implements module.Switches.
func (s *Set) Changed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}

// Reload reads which switches are off, and tells those waiting on
// Changed when that differs from what was known.
func (s *Set) Reload(ctx context.Context) error {
	states, err := stored(ctx, s.pool)
	if err != nil {
		return err
	}
	s.apply(ctx, states)
	return nil
}

// apply takes states as what the database has.
func (s *Set) apply(ctx context.Context, states map[string]row) {
	off := map[string]bool{}
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, st := range states {
		switch err := s.check(name); {
		case err != nil:
			// A row no admin can set now (a module renamed, or made always
			// on, since): it switches nothing, said once per process.
			if !s.ignored[name] {
				s.ignored[name] = true
				s.logger.LogAttrs(ctx, slog.LevelWarn, "a stored switch is ignored", slog.String("switch", name), slog.Any("error", err))
			}
		case !st.on:
			off[name] = true
		}
	}
	if !maps.Equal(off, s.off) {
		s.off = off
		close(s.changed)
		s.changed = make(chan struct{})
	}
}

// changedChannel is the PostgreSQL notification channel a switch's change
// notifies in its transaction (put), so every process learns of it once
// it commits.
const changedChannel = "aiyori_switches"

// Listen has Keep read the switches again for every change committed on
// any process, and after each reconnect for what changed meanwhile, on a
// connection of its own (rho-kit's outbox Listen, as the relay hears the
// work role's commits); it runs until ctx ends.
func (s *Set) Listen(ctx context.Context) error {
	return kitoutbox.Listen(ctx, s.pool.Pool(), changedChannel, func() {
		select {
		case s.wake <- struct{}{}:
		default: // a read is asked for already
		}
	})
}

// Keep reads the switches whenever Listen asks and every reread besides,
// until ctx ends. A read that fails is tried again with backoff until it
// succeeds, keeping what was known meanwhile.
func (s *Set) Keep(reread time.Duration) func(context.Context) error {
	return func(ctx context.Context) error {
		tick := time.NewTicker(reread)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-s.wake:
			case <-tick.C:
			}
			_ = retry.DoWith(ctx, retry.WorkerPolicy(), s.Reload, retry.WithOnRetry(func(err error, attempt int, delay time.Duration) {
				s.logger.LogAttrs(ctx, slog.LevelWarn, "read the kill switches",
					slog.Any("error", err), slog.Int("attempt", attempt), slog.Duration("again_in", delay))
			}))
		}
	}
}
