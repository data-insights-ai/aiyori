// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/redact"
)

// ErrDemoAccounts: the database holds demo accounts while demo mode is
// off. The api refuses to start on it, so a demo database never runs as
// a workspace.
var ErrDemoAccounts = redact.Safe("identity: the database holds demo accounts and DEMO_MODE is off; a demo database never runs as a workspace")

// ErrNotADemo: demo mode is on, and the database holds accounts but no
// demo account: a workspace, which demo mode must not open to anyone.
var ErrNotADemo = redact.Safe("identity: DEMO_MODE is on and the database holds a workspace's accounts; demo mode runs only on an empty or a demo database")

// DemoKind is what a demo account is.
type DemoKind string

// The kinds. A persona is a fictional author of the demo's seed, which
// nothing public signs in as; a visitor is the one-time account of one
// visit, erased when the visit ends.
const (
	DemoPersona DemoKind = "persona"
	DemoVisitor DemoKind = "visitor"
)

// DemoSettings are demo mode's (DEMO_MODE): the visitors' language, how
// many visitors may exist at once, and how often one address may start a
// visit.
type DemoSettings struct {
	Language    string
	MaxVisitors int
	// PerAddress bounds the visits per client address; nil: no bound.
	PerAddress Limiter
}

// WithDemo turns on demo mode: the sign-in options say so, and anyone
// starts a visit as a new visitor account (StartDemoVisit). Without it
// nothing of the demo is reachable.
func WithDemo(d DemoSettings) Option { return func(s *Service) { s.demo = &d } }

// Demo reports whether demo mode is on.
func (s *Service) Demo() bool { return s.demo != nil }

// CheckDemo keeps a demo database and a workspace apart; the api runs it
// at start and the reset before it empties anything. Outside demo mode it
// refuses a database that holds demo accounts (ErrDemoAccounts); in demo
// mode one that holds any account, erased ones included, but no demo
// account (ErrNotADemo), so demo mode never opens a workspace to anyone.
func (s *Service) CheckDemo(ctx context.Context) error {
	ids, err := s.store.DemoAccountIDs(ctx)
	if err != nil {
		return fmt.Errorf("list demo accounts: %w", err)
	}
	switch {
	case !s.Demo() && len(ids) > 0:
		return ErrDemoAccounts
	case !s.Demo(), len(ids) > 0:
		return nil
	}
	any, err := s.store.AnyAccount(ctx)
	switch {
	case err != nil:
		return fmt.Errorf("look for accounts: %w", err)
	case any:
		return ErrNotADemo
	}
	return nil
}

// refuseInDemo refuses, in demo mode, what would send a visitor's data
// out of the demo or outlive the visit.
func (s *Service) refuseInDemo(what string) error {
	if s.Demo() {
		return fmt.Errorf("%w: %s is off on a demo instance", ErrForbidden, what)
	}
	return nil
}

// refuseDemoAccount keeps a demo account disabled outside demo mode
// (ErrForbidden): on a database the api refuses to start on, this is the
// second line.
func (s *Service) refuseDemoAccount(ctx context.Context, userID uuid.UUID) error {
	if s.Demo() {
		return nil
	}
	ids, err := s.store.DemoAccountIDs(ctx)
	switch {
	case err != nil:
		return fmt.Errorf("list demo accounts: %w", err)
	case slices.Contains(ids, userID):
		return fmt.Errorf("%w: a demo account is enabled only in demo mode", ErrForbidden)
	}
	return nil
}

// DemoLanguage is the language of the demo's seed and visitors; empty
// outside demo mode.
func (s *Service) DemoLanguage() string {
	if s.demo == nil {
		return ""
	}
	return s.demo.Language
}
