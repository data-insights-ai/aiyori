// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package compliance holds what the GDPR and ISO 27001 ask of the data as
// a whole: the retention policy of the workspace and its channels and the
// sweep that applies it, a person's data export and the deletion of
// accounts (docs/adr/0016-retention-and-personal-data.md). It keeps only
// the policies and the pending deletions in its schema; it asks the core
// through ports and every module through its registered part of a
// person's data (internal/module.Personal).
package compliance

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// The errors the service returns besides the other modules' own.
var (
	// ErrInvalidInput: a period outside its bounds, or a direct conversation.
	ErrInvalidInput = errors.New("compliance: invalid input")
	// ErrNotFound: no such stored policy or deletion.
	ErrNotFound = errors.New("compliance: not found")
)

// Day is the unit of every period.
const Day = 24 * time.Hour

// The bounds of a period, in days.
const (
	MaxMessageDays      = 36500
	MaxNotificationDays = 3650
)

// Policy is how long the workspace keeps messages and notifications.
type Policy struct {
	// MessageDays keeps messages, by their thread's first message; 0 for ever.
	MessageDays int
	// NotificationReadDays keeps read notifications, NotificationDays all.
	NotificationReadDays int
	NotificationDays     int
}

// DefaultPolicy keeps messages for ever, read notifications 90 days and
// all of them a year, as docs/explanation/notifications.md did.
var DefaultPolicy = Policy{NotificationReadDays: 90, NotificationDays: 365}

func (p Policy) check() error {
	switch {
	case p.MessageDays < 0 || p.MessageDays > MaxMessageDays:
		return fmt.Errorf("%w: messageDays: 0 for ever, or 1 to %d", ErrInvalidInput, MaxMessageDays)
	case p.NotificationDays < 1 || p.NotificationDays > MaxNotificationDays:
		return fmt.Errorf("%w: notificationDays: 1 to %d", ErrInvalidInput, MaxNotificationDays)
	case p.NotificationReadDays < 1 || p.NotificationReadDays > p.NotificationDays:
		return fmt.Errorf("%w: notificationReadDays: 1 to notificationDays", ErrInvalidInput)
	}
	return nil
}

// notifications are the periods the sweep applies: none outlives the
// messages it leads to.
func (p Policy) notifications() (read, all int) {
	all = p.NotificationDays
	if p.MessageDays > 0 {
		all = min(all, p.MessageDays)
	}
	return min(p.NotificationReadDays, all), all
}

// ChannelPolicy is a channel's own, shorter message retention.
type ChannelPolicy struct {
	ChannelID   uuid.UUID
	MessageDays int
}

// ChannelRetention is a channel's own period (0 when it follows the
// workspace) and the one that applies, the shorter of the two (0 for ever).
type ChannelRetention struct {
	ChannelID     uuid.UUID
	MessageDays   int
	EffectiveDays int
}

// shorter is the shorter of two periods where 0 is for ever.
func shorter(a, b int) int {
	switch {
	case a == 0:
		return b
	case b == 0:
		return a
	}
	return min(a, b)
}

// Fixed are the periods the server's configuration sets.
type Fixed struct {
	// RunRetention is how long an assistant run names who asked for it
	// (ASSISTANT_RUN_RETENTION).
	RunRetention time.Duration
	// AuditRetention is how long audit entries are kept (AUDIT_RETENTION_DAYS).
	AuditRetention time.Duration
}

// DefaultRunRetention is ten years: the billing period and the legal
// period for keeping invoices and their records.
const DefaultRunRetention = 3653 * Day

// Service answers the compliance operations and runs the sweep.
type Service struct {
	deps  Deps
	fixed Fixed
	now   func() time.Time
	// logger gets what the sweep dropped.
	logger *slog.Logger
}

// Deps are the service's store, the core it orchestrates and every
// registered part of a person's data (docs/adr/0018-feature-modules.md);
// a module adds a part, never a field.
type Deps struct {
	Store         Store
	Accounts      Accounts
	Chats         Chats
	Notifications Notifications
	Audit         Audit
	// Parts are the modules' parts, in the order of the module list.
	Parts []module.PersonalPart
	// Hold is legal hold, whose holds keep what an erasure names it kept;
	// nil holds none.
	Hold Hold
}

// Option changes how a Service is built; tests use them.
type Option func(*Service)

// WithClock makes the service read the time from now.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// WithLogger logs the deletions the sweep drops to logger.
func WithLogger(logger *slog.Logger) Option { return func(s *Service) { s.logger = logger } }

// NewService builds the service.
func NewService(deps Deps, fixed Fixed, opts ...Option) *Service {
	if deps.Hold == nil {
		deps.Hold = NoHold{}
	}
	if fixed.RunRetention == 0 {
		fixed.RunRetention = DefaultRunRetention
	}
	s := &Service{deps: deps, fixed: fixed, now: time.Now, logger: slog.Default()}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *Service) record(ctx context.Context, action audit.Action, target string, details map[string]string) {
	p, _ := identity.PrincipalFrom(ctx)
	s.deps.Audit.Record(ctx, audit.Entry{Action: action, Target: target, Actor: p.UserID, KeyID: p.KeyID, Details: details})
}

func userTarget(id uuid.UUID) string    { return "users/" + id.String() }
func channelTarget(id uuid.UUID) string { return "channels/" + id.String() }
