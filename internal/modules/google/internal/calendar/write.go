// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package calendar

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// The bounds of an event a person writes, Google's own.
const (
	maxTitle       = 1024
	maxDescription = 8192
	maxAttendees   = 50
)

// ErrNoWrite: none of the person's accounts lets Aiyori change events.
var ErrNoWrite = fmt.Errorf("%w: connect your Google account with changing your events under Settings → Connectors first", google.ErrConflict)

// eventID is the form of Google's event ids, an occurrence's too.
var eventID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,1000}$`)

// EventInput is an event a person creates, changes or deletes: in which
// of their accounts (their first that may change events when empty) and
// calendars (their primary when empty), which event (to change or
// delete), and what it sets.
type EventInput struct {
	Account    string
	CalendarID string
	EventID    string
	google.EventChange
}

// Written is an event as a change left it, and the account it is in.
type Written struct {
	Account string
	Event   google.CalendarEvent
}

// writer is a person's calendar at one tool to change, with their token
// for account and the calendar the input names.
type writer struct {
	cal      google.CalendarWriter
	access   string
	account  string
	calendar string
}

// CreateEvent creates an event in the writer's calendar, audited
// without its content.
func (s *Service) CreateEvent(ctx context.Context, w google.Writer, in EventInput) (Written, error) {
	if err := checkEvent(in.EventChange, true); err != nil {
		return Written{}, err
	}
	return s.write(ctx, w, in, audit.CalendarEventCreated, func(r writer) (google.CalendarEvent, error) {
		return r.cal.CreateEvent(ctx, r.access, r.calendar, in.EventChange)
	})
}

// UpdateEvent changes the fields in sets of one of the writer's events.
func (s *Service) UpdateEvent(ctx context.Context, w google.Writer, in EventInput) (Written, error) {
	if !eventID.MatchString(in.EventID) {
		return Written{}, google.Invalid("eventId", "an event's id from calendar_events")
	}
	if err := checkEvent(in.EventChange, false); err != nil {
		return Written{}, err
	}
	return s.write(ctx, w, in, audit.CalendarEventUpdated, func(r writer) (google.CalendarEvent, error) {
		return r.cal.UpdateEvent(ctx, r.access, r.calendar, in.EventID, in.EventChange)
	})
}

// DeleteEvent deletes one of the writer's events, telling its attendees
// when in.Notify.
func (s *Service) DeleteEvent(ctx context.Context, w google.Writer, in EventInput) (Written, error) {
	if !eventID.MatchString(in.EventID) {
		return Written{}, google.Invalid("eventId", "an event's id from calendar_events")
	}
	return s.write(ctx, w, in, audit.CalendarEventDeleted, func(r writer) (google.CalendarEvent, error) {
		return google.CalendarEvent{ID: in.EventID, CalendarID: r.calendar}, r.cal.DeleteEvent(ctx, r.access, r.calendar, in.EventID, in.Notify)
	})
}

// write runs fn with the writer's first tool where they connected
// in.Account with AccessCalendarWrite, in a calendar of theirs, and audits
// what it did by ids and counts.
func (s *Service) write(
	ctx context.Context, w google.Writer, in EventInput, action audit.Action, fn func(writer) (google.CalendarEvent, error),
) (Written, error) {
	r, err := s.writerOf(ctx, w, in)
	if err != nil {
		return Written{}, err
	}
	e, err := fn(r)
	if err != nil {
		return Written{}, refused(err)
	}
	attendees := 0
	if in.Attendees != nil {
		attendees = len(*in.Attendees)
	}
	s.RecordWrite(ctx, w, action, "users/"+w.PersonID.String(), r.account, map[string]string{
		"event": e.ID, "attendees": strconv.Itoa(attendees), "notified": strconv.FormatBool(in.Notify && attendees > 0),
	})
	return Written{Account: r.account, Event: e}, nil
}

// writerOf is the writer's first tool where they connected in.Account
// with AccessCalendarWrite, in a calendar of theirs.
func (s *Service) writerOf(ctx context.Context, w google.Writer, in EventInput) (writer, error) {
	if err := s.CheckPerson(ctx, w); err != nil {
		return writer{}, err
	}
	if s.CalendarWriter == nil {
		return writer{}, ErrNoWrite
	}
	c, err := s.conns.Connection(ctx, w.PersonID, in.Account, google.AccessCalendarWrite)
	if errors.Is(err, google.ErrNotConnected) {
		return writer{}, ErrNoWrite
	}
	if err != nil {
		return writer{}, err
	}
	access, err := s.conns.Access(ctx, c)
	if err != nil {
		return writer{}, err
	}
	r := writer{cal: s.CalendarWriter, access: access, account: c.Account}
	if r.calendar, err = s.ownCalendar(ctx, access, in.CalendarID); err != nil {
		return writer{}, refused(err)
	}
	return r, nil
}

// Attendees are whom a change or deletion of the event in names tells:
// none unless it notifies them, else its attendees now and those the
// change sets, by address in lower case, so the assistant's rules check
// them before it runs; an error when one has none, so the change asks (docs/explanation/trust-rules.md).
func (s *Service) Attendees(ctx context.Context, w google.Writer, in EventInput) ([]string, error) {
	if !in.Notify {
		return []string{}, nil
	}
	if !eventID.MatchString(in.EventID) {
		return nil, google.Invalid("eventId", "an event's id from calendar_events")
	}
	if err := checkEvent(in.EventChange, false); err != nil {
		return nil, err
	}
	r, err := s.writerOf(ctx, w, in)
	if err != nil {
		return nil, err
	}
	e, err := r.cal.Event(ctx, r.access, r.calendar, in.EventID)
	if err != nil {
		return nil, refused(err)
	}
	out := make([]string, len(e.Attendees))
	for i, a := range e.Attendees {
		if a.Email == "" {
			return nil, fmt.Errorf("%w: an attendee of the event has no address", google.ErrUnavailable)
		}
		out[i] = a.Email
	}
	if in.Attendees != nil {
		out = append(out, *in.Attendees...)
	}
	for i, a := range out {
		out[i] = connectors.AccountAddress(a)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// ownCalendar is id when it is one of the person's own calendars, their
// primary when it is empty: an event goes only into a calendar of theirs.
func (s *Service) ownCalendar(ctx context.Context, access, id string) (string, error) {
	cals, err := s.Calendars.Calendars(ctx, access)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(cals, func(c google.Calendar) bool { return id == c.ID || id == "" && c.Primary })
	if i < 0 {
		return "", google.Invalid("calendarId", "one of your own calendars from calendar_events, or none for your primary")
	}
	return cals[i].ID, nil
}

// refused is a grant the tool refused as ErrNotConnected: the person
// connects the account again.
func refused(err error) error {
	if errors.Is(err, google.ErrGrantRefused) {
		return google.ErrNotConnected
	}
	return err
}

// checkEvent checks what an event sets; a new one needs a title, a start
// and an end. Attendees are addresses, normalized.
func checkEvent(e google.EventChange, create bool) error {
	switch {
	case create && (e.Title == nil || *e.Title == "" || e.Start == nil || e.End == nil):
		return google.Invalid("title, start and end", "set for a new event")
	case longer(e.Title, maxTitle) || longer(e.Location, maxTitle):
		return google.Invalid("title and location", fmt.Sprintf("at most %d characters", maxTitle))
	case longer(e.Description, maxDescription):
		return google.Invalid("description", fmt.Sprintf("at most %d characters", maxDescription))
	case e.Start != nil && e.End != nil && !e.End.After(*e.Start):
		return google.Invalid("end", "after start")
	}
	return checkAttendees(e.Attendees)
}

// longer reports whether the text set is longer than limit characters.
func longer(text *string, limit int) bool {
	return text != nil && utf8.RuneCountInString(*text) > limit
}

// checkAttendees normalizes the attendees set to their addresses.
func checkAttendees(list *[]string) error {
	if list == nil {
		return nil
	}
	if len(*list) > maxAttendees {
		return google.Invalid("attendees", fmt.Sprintf("at most %d", maxAttendees))
	}
	for i, a := range *list {
		addr, err := mail.ParseAddress(a)
		// The parsed name and address too: ParseAddress decodes what the
		// raw text hides.
		if err != nil || module.Disguised(a) || module.Disguised(addr.Name) || module.Disguised(addr.Address) {
			return google.Invalid("attendees", "email addresses, without invisible or direction characters")
		}
		(*list)[i] = connectors.AccountAddress(addr.Address)
	}
	return nil
}
