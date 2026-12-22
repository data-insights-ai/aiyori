// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// Access is what Aiyori may do at the tool besides creating calls. A person
// grants their own in one consent, where Google lets them untick each:
// their calendars' free and busy times, the events' details and changing
// events, their Drive and changing files, editing documents, their mail,
// drafts, sending and labeling. Only the person's own connection
// grants them (connections.ReachFor).
type Access string

// The accesses a connection may hold.
const (
	AccessCalendar        Access = "calendar"
	AccessCalendarDetails Access = "calendarDetails"
	AccessDrive           Access = "drive"
	// AccessPersonalMail reads a person's own mail, acting as them, for
	// them alone: their assistant and what they share (internal/mymail).
	AccessPersonalMail Access = "personalMail"
	// AccessPersonalMailDrafts puts a reply into a person's own Gmail as a
	// draft, acting as them, when they ask for it alone; they send it from
	// Gmail (internal/mymail). Google's
	// scope for drafts (gmail.compose) would let a draft be sent; Aiyori
	// never does.
	AccessPersonalMailDrafts Access = "personalMailDrafts"
	// AccessCalendarWrite creates, changes and deletes events in the
	// person's own calendars, acting as them, when they or their
	// assistant with their yes asks for it (internal/calendar).
	AccessCalendarWrite Access = "calendarWrite"
	// AccessDriveWrite creates files in the person's Drive and changes,
	// moves and renames any file they may edit (internal/drive).
	AccessDriveWrite Access = "driveWrite"
	// AccessDocuments reads and edits the structure of the person's
	// Google Docs, Sheets and Slides (internal/documents).
	AccessDocuments Access = "documents"
	// AccessPersonalMailSend sends mail from the person's own Gmail, a new
	// one or a reply (internal/mymail).
	AccessPersonalMailSend Access = "personalMailSend"
	// AccessPersonalMailModify labels, archives and marks the person's own
	// mails read or unread, never deleting one (internal/mymail).
	AccessPersonalMailModify Access = "personalMailModify"
)

// Accesses are the known accesses, in the order the contract lists them.
var Accesses = []Access{
	AccessCalendar, AccessCalendarDetails, AccessCalendarWrite, AccessDrive, AccessDriveWrite, AccessDocuments,
	AccessPersonalMail, AccessPersonalMailDrafts, AccessPersonalMailSend, AccessPersonalMailModify,
}

// Holds says whether the connection's grant includes a.
func (c Connection) Holds(a Access) bool { return slices.Contains(c.Access, a) }

// Calendars reads a person's calendars at a tool with their access token
// (internal/google for Google Calendar). A token the tool refuses is
// ErrGrantRefused.
type Calendars interface {
	// Calendars lists the calendars the person shows, primary first.
	Calendars(ctx context.Context, access string) ([]Calendar, error)
	// FreeBusy is each calendar's busy times between from and to, by id;
	// one the tool cannot read is left out.
	FreeBusy(ctx context.Context, access string, ids []string, from, to time.Time) (map[string][]Busy, error)
	// Events are a calendar's events between from and to, in their order.
	Events(ctx context.Context, access, id string, from, to time.Time) ([]CalendarEvent, error)
}

// Calendar is one of a person's calendars.
type Calendar struct {
	ID       string
	Name     string
	Primary  bool
	TimeZone string
}

// Busy is a time a calendar is taken.
type Busy struct {
	Start, End time.Time
}

// CalendarEvent is an event with its details: what a person who chose to
// share them lets their assistant read. Response is the person's own
// answer to an invitation; Free an event that does not block the time.
type CalendarEvent struct {
	// ID is the tool's id of the event (of one occurrence of a series),
	// which a change names; Link opens it.
	ID         string
	Link       string
	CalendarID string
	Title      string
	Location   string
	Start, End time.Time
	AllDay     bool
	Free       bool
	Response   string
	// Attendees are the others invited, by address: a change names them by
	// it, and rules check it, never the name anyone may give themselves.
	Attendees []MailAddress
}

// ErrNoCalendar: the person has not connected their calendar, or not let
// their assistant read the events' details; they connect it in the
// settings.
var ErrNoCalendar = fmt.Errorf("%w: connect your calendar in the settings first", ErrConflict)

// CalendarWriter changes the events of a person's calendars with their
// access token (internal/google for Google Calendar). A token the tool
// refuses is ErrGrantRefused; an event it does not know ErrNotFound.
type CalendarWriter interface {
	CreateEvent(ctx context.Context, access, calendarID string, e EventChange) (CalendarEvent, error)
	// UpdateEvent writes the fields e sets and leaves the others.
	UpdateEvent(ctx context.Context, access, calendarID, eventID string, e EventChange) (CalendarEvent, error)
	// DeleteEvent deletes it, telling its attendees when notify.
	DeleteEvent(ctx context.Context, access, calendarID, eventID string, notify bool) error
	// Event reads one event as it is now, with its attendees: whom a
	// change or a deletion tells.
	Event(ctx context.Context, access, calendarID, eventID string) (CalendarEvent, error)
}

// EventChange is an event as a person writes it: each field set (not nil)
// is written. A whole day's event takes the dates of Start and End, End
// the day after its last. Attendees are addresses, which get Google's
// invitation, and its changes, only when Notify.
type EventChange struct {
	Title       *string
	Description *string
	Location    *string
	Start, End  *time.Time
	AllDay      bool
	Attendees   *[]string
	Notify      bool
}
