// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google

import (
	"context"
	"log/slog"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Audit records what is read and changed in a person's Google account;
// the audit log satisfies it.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Kinds tell what accounts are, so a change in a Google account is a
// person's own; the identity service answers it.
type Kinds interface {
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
}

// Ports are what the service works on.
type Ports struct {
	// Connections are the people's own Google connections, which the
	// connectors module keeps (docs/explanation/connectors.md).
	Connections Connections
	// Calendars read the people's calendars with their connection;
	// CalendarWriter, DriveWriter and Documents change their events,
	// files and documents with their own connection, never the
	// organization's. Nil leaves that part out (a test's fakes).
	Calendars      Calendars
	CalendarWriter CalendarWriter
	DriveWriter    DriveWriter
	Documents      Documents
	// Drive reads the files people can open with their own connection.
	Drive Drive
	// Gmail reads, drafts, sends and organizes a person's own mail as them
	// (AccessPersonalMail and the accesses beside it).
	Gmail Gmail
	// Drafts bounds the reply drafts a person puts into their Gmail (the
	// api's keyed limiter LimiterDrafts); nil, unbounded (a test's fakes).
	Drafts Limiter
	// Senders bounds the mails a person sends from their own Gmail (the
	// api's keyed limiter LimiterMailSenders); nil, unbounded.
	Senders Limiter
	// API sends the other modules' requests to Google (Send); nil, none
	// (a test's fakes).
	API   API
	Kinds Kinds
	Audit Audit
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Logger notes what fails after the caller got their answer; nil
	// discards it.
	Logger *slog.Logger
}

// Service is what the module does; its parts act for the caller in the
// context (identity.PrincipalFrom) or for the person a tool call names.
type Service struct {
	Ports
	// askers add the other modules' scopes to every sign-in (AskAlso).
	askers []ScopeAsker
}

// NewService builds the service.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Logger == nil {
		p.Logger = slog.New(slog.DiscardHandler)
	}
	return &Service{Ports: p}
}

// Record notes a read by the caller in ctx. Details name ids, never what
// was read.
func (s *Service) Record(ctx context.Context, action audit.Action, target string, details map[string]string) {
	if s.Audit == nil {
		return
	}
	p, _ := identity.PrincipalFrom(ctx) // every read has a caller; a missing one records as unknown
	s.Audit.Record(ctx, audit.Entry{Action: action, Target: target, Actor: p.UserID, KeyID: p.KeyID, Details: details})
}

// ScopeAsker is another module's use of a person's Google grant, which
// every sign-in asks for besides the accesses the person picks: the
// meetings module's video calls. installation tells whether the sign-in
// uses the installation's app, whose project brings what a person's own
// app does not (the calls' transcripts, through its Pub/Sub topic).
type ScopeAsker func(ctx context.Context, installation bool) ([]string, error)

// AskAlso adds a's scopes to every sign-in, while the modules are built:
// the module that uses the grant contributes them, so this one names no
// module that builds on it.
func (s *Service) AskAlso(a ScopeAsker) { s.askers = append(s.askers, a) }

// AlsoAsked are the scopes the other modules ask a sign-in for
// (AskAlso).
func (s *Service) AlsoAsked(ctx context.Context, installation bool) ([]string, error) {
	var out []string
	for _, a := range s.askers {
		scopes, err := a(ctx, installation)
		if err != nil {
			return nil, err
		}
		out = append(out, scopes...)
	}
	return out, nil
}
