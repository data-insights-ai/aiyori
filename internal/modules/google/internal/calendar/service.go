// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package calendar is a person's calendars at the tool they connected
// (Google Calendar through their own connection, internal/connections):
// the free and busy times, by default all that is read, and the events'
// details once the person chose to let them be read (service.go), and the
// tools their assistant reads them with while it drafts for them
// (tools.go).
package calendar

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/connections"
)

// MaxRange is the longest time read at once.
const MaxRange = 31 * 24 * time.Hour

// Service reads the people's calendars on the module's facade, with
// their connections.
type Service struct {
	*google.Service
	conns *connections.Service
}

// NewService returns the part on the module's facade and the connections.
func NewService(core *google.Service, conns *connections.Service) *Service {
	return &Service{Service: core, conns: conns}
}

// FreeBusy are a person's calendars with their busy times in a range,
// in the time zone of their primary calendar, and the account read.
type FreeBusy struct {
	Account   string
	TimeZone  string
	Calendars []CalendarBusy
}

// CalendarBusy is one calendar and its busy times.
type CalendarBusy struct {
	google.Calendar
	Busy []google.Busy
}

// Events are the events of a person's calendars in a range, and the
// account read.
type Events struct {
	Account   string
	TimeZone  string
	Calendars []google.Calendar
	Events    []google.CalendarEvent
}

// FreeBusy reads the caller's free and busy times between from and to:
// which times are taken, never what takes them. ErrNoCalendar without a
// calendar connected. account picks one of the caller's accounts, their
// first with a calendar when empty.
func (s *Service) FreeBusy(ctx context.Context, account string, from, to time.Time) (FreeBusy, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return FreeBusy{}, err
	}
	return s.FreeBusyOf(ctx, p.UserID, account, from, to)
}

// FreeBusyOf is FreeBusy of person, for their assistant.
func (s *Service) FreeBusyOf(ctx context.Context, person uuid.UUID, account string, from, to time.Time) (FreeBusy, error) {
	if err := checkRange(from, to); err != nil {
		return FreeBusy{}, err
	}
	var out FreeBusy
	err := s.read(ctx, person, account, google.AccessCalendar, func(r reader, cals []google.Calendar) error {
		out.Account = r.account
		busy, err := r.cal.FreeBusy(ctx, r.access, ids(cals), from, to)
		if err != nil {
			return err
		}
		out.TimeZone = zoneOf(cals)
		for _, c := range cals {
			if b, ok := busy[c.ID]; ok {
				out.Calendars = append(out.Calendars, CalendarBusy{Calendar: c, Busy: b})
			}
		}
		return nil
	})
	return out, err
}

// Events reads the caller's events between from and to, with their
// titles, places and attendees; ErrNoCalendar unless they chose to let
// them be read. account picks one of the caller's accounts, as for
// FreeBusy.
func (s *Service) Events(ctx context.Context, account string, from, to time.Time) (Events, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Events{}, err
	}
	return s.EventsOf(ctx, p.UserID, account, from, to)
}

// EventsOf is Events of person, for their assistant.
func (s *Service) EventsOf(ctx context.Context, person uuid.UUID, account string, from, to time.Time) (Events, error) {
	if err := checkRange(from, to); err != nil {
		return Events{}, err
	}
	var out Events
	err := s.read(ctx, person, account, google.AccessCalendarDetails, func(r reader, cals []google.Calendar) error {
		out.Account, out.TimeZone, out.Calendars = r.account, zoneOf(cals), cals
		for _, c := range cals {
			list, err := r.cal.Events(ctx, r.access, c.ID, from, to)
			if err != nil {
				return err
			}
			out.Events = append(out.Events, list...)
		}
		slices.SortStableFunc(out.Events, func(a, b google.CalendarEvent) int { return a.Start.Compare(b.Start) })
		return nil
	})
	return out, err
}

// reader is a person's calendars at one tool with their access token
// for account.
type reader struct {
	cal     google.Calendars
	access  string
	account string
}

// read runs fn on the person's calendars at the first tool where they
// connected account (their first account, when empty) with a: the
// details only while they let them be read, which an access they took
// back no longer holds. A grant the tool refused is ErrNotConnected, and
// they connect the account again.
func (s *Service) read(ctx context.Context, person uuid.UUID, account string, a google.Access, fn func(reader, []google.Calendar) error) error {
	if s.Calendars == nil {
		return google.ErrNoCalendar
	}
	c, err := s.conns.Connection(ctx, person, account, a)
	if errors.Is(err, google.ErrNotConnected) {
		return google.ErrNoCalendar
	}
	if err != nil {
		return err
	}
	access, err := s.conns.Access(ctx, c)
	if err != nil {
		return err
	}
	r := reader{cal: s.Calendars, access: access, account: c.Account}
	cals, err := r.cal.Calendars(ctx, access)
	if err == nil {
		err = fn(r, cals)
	}
	if errors.Is(err, google.ErrGrantRefused) {
		return google.ErrNotConnected
	}
	return err
}

// checkRange refuses a range that ends before it starts or is longer than
// MaxRange.
func checkRange(from, to time.Time) error {
	if from.IsZero() || !to.After(from) || to.Sub(from) > MaxRange {
		return google.Invalid("to", "after from, at most 31 days later")
	}
	return nil
}

func ids(cals []google.Calendar) []string {
	out := make([]string, len(cals))
	for i, c := range cals {
		out[i] = c.ID
	}
	return out
}

// zoneOf is the primary calendar's time zone.
func zoneOf(cals []google.Calendar) string {
	for _, c := range cals {
		if c.Primary {
			return c.TimeZone
		}
	}
	return ""
}
