// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package calendar_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/googletest"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/calendar"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/connections"
)

// setup is the calendar on fakes: Google's calendar in memory, and a
// person whose Google accounts the connectors module keeps (kept).
type setup struct {
	t      *testing.T
	cal    *googletest.Calendar
	kept   *googletest.Connections
	part   *calendar.Service
	person context.Context
	userID uuid.UUID
	now    time.Time
	helper uuid.UUID
	audit  *audittest.Recorder
}

func newSetup(t *testing.T) *setup {
	t.Helper()
	s := &setup{
		t: t, kept: googletest.NewConnections(), now: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		helper: uuid.NewV7(), audit: &audittest.Recorder{},
	}
	s.cal = googletest.NewCalendar()
	core := google.NewService(google.Ports{
		Connections: s.kept, Calendars: s.cal, CalendarWriter: s.cal,
		Kinds: googletest.Kinds{s.helper: true}, Audit: s.audit,
		Now: func() time.Time { return s.now },
	})
	s.part = calendar.NewService(core, connections.NewService(core))
	s.userID = uuid.NewV7()
	s.person = identity.WithPrincipal(t.Context(), identity.Principal{UserID: s.userID, Role: identity.RoleMember, SessionID: uuid.NewV7()})
	return s
}

// connect is the person having connected account, granting access, under
// Settings → Connectors; its access token is token.
func (s *setup) connect(account, token string, access ...google.Access) google.Connection {
	s.t.Helper()
	s.cal.Users[token] = account
	return s.kept.Connect(google.Connection{UserID: s.userID, Account: account, Access: access}, token)
}

func (s *setup) day() (time.Time, time.Time) { return s.now, s.now.Add(24 * time.Hour) }

// Free and busy times are read only once the person connected their
// calendar, say which times are taken, never what takes them, and name
// the account read.
func TestFreeBusyNeedsTheCalendarAndShowsOnlyTimes(t *testing.T) {
	t.Parallel()
	s := newSetup(t)
	from, to := s.day()
	if _, err := s.part.FreeBusy(s.person, "", from, to); !errors.Is(err, google.ErrNoCalendar) {
		t.Fatalf("without a connection: %v", err)
	}
	s.connect("ada@example.org", "access-0")
	if _, err := s.part.FreeBusy(s.person, "", from, to); !errors.Is(err, google.ErrNoCalendar) {
		t.Fatalf("with calls alone: %v", err)
	}
	s.connect("ada@example.net", "access-1", google.AccessCalendar)
	s.cal.Busy["me"] = []google.Busy{
		{Start: s.now.Add(time.Hour), End: s.now.Add(2 * time.Hour)},
		{Start: s.now.Add(48 * time.Hour), End: s.now.Add(49 * time.Hour)},
	}
	fb, err := s.part.FreeBusy(s.person, "", from, to)
	if err != nil {
		t.Fatal(err)
	}
	if fb.Account != "ada@example.net" || fb.TimeZone != "Europe/Vienna" || len(fb.Calendars) != 2 ||
		len(fb.Calendars[0].Busy) != 1 || len(fb.Calendars[1].Busy) != 0 {
		t.Errorf("free/busy %+v", fb)
	}
	if _, err := s.part.FreeBusy(s.person, "ada@example.org", from, to); !errors.Is(err, google.ErrInvalidInput) {
		t.Errorf("an account without its calendar: %v", err)
	}
	if _, err := s.part.Events(s.person, "", from, to); !errors.Is(err, google.ErrNoCalendar) {
		t.Errorf("events without details: %v", err)
	}
	if slices.ContainsFunc(s.cal.Reads(), func(r string) bool { return strings.HasPrefix(r, "events") }) {
		t.Errorf("read events: %v", s.cal.Reads())
	}
	if _, err := s.part.FreeBusy(s.person, "", from, from.Add(32*24*time.Hour)); !errors.Is(err, google.ErrInvalidInput) {
		t.Errorf("a range of 32 days: %v", err)
	}
}

// The details are read only from an account whose connection the person
// lets be used for them (the access calendarDetails).
func TestDetailsNeedTheirAccess(t *testing.T) {
	t.Parallel()
	s := newSetup(t)
	from, to := s.day()
	s.connect("ada@example.org", "access-1", google.AccessCalendar)
	if _, err := s.part.Events(s.person, "", from, to); !errors.Is(err, google.ErrNoCalendar) {
		t.Fatalf("details without the access: %v", err)
	}
	s.connect("ada@example.net", "access-2", google.AccessCalendar, google.AccessCalendarDetails)
	s.cal.ByID["team"] = []google.CalendarEvent{
		{CalendarID: "team", Title: "Review", Start: s.now.Add(time.Hour), End: s.now.Add(2 * time.Hour),
			Attendees: []google.MailAddress{{Name: "Bob", Email: "bob@example.org"}}},
	}
	ev, err := s.part.Events(s.person, "", from, to)
	if err != nil || ev.Account != "ada@example.net" || len(ev.Events) != 1 || ev.Events[0].Title != "Review" {
		t.Fatalf("events %+v %v", ev, err)
	}
}

// The tools act for the run's person whatever the input says, read the
// account named and say which; a grant Google refused asks to connect
// again.
func TestTheToolsActForTheRunsPerson(t *testing.T) {
	t.Parallel()
	s := newSetup(t)
	tools := calendar.NewTools(s.part)
	at := module.AssistantToolContext{PersonID: s.userID, AssistantID: uuid.NewV7()}
	c := s.connect("ada@example.org", "access-1", google.AccessCalendar)
	s.cal.Busy["me"] = []google.Busy{{Start: s.now.Add(time.Hour), End: s.now.Add(2 * time.Hour)}}
	stranger := uuid.NewV7()
	input, _ := json.Marshal(map[string]any{"from": s.now, "to": s.now.Add(24 * time.Hour), "personId": stranger.String(), "account": "ada@example.org"})
	res, err := tools.Call(t.Context(), at, calendar.FreeBusyTool, input)
	if err != nil || !strings.Contains(res.Text, `"busy"`) || !strings.Contains(res.Text, `"account":"ada@example.org"`) ||
		!strings.Contains(res.Text, "Europe/Vienna") {
		t.Fatalf("free/busy: %+v %v", res, err)
	}
	var problem *module.ToolProblem
	if _, err := tools.Call(t.Context(), at, calendar.EventsTool, input); !errors.Is(err, google.ErrNoCalendar) || !errors.As(err, &problem) {
		t.Errorf("events without details: %v", err)
	}
	if _, err := tools.Call(t.Context(), module.AssistantToolContext{PersonID: stranger}, calendar.FreeBusyTool, input); !errors.Is(err, google.ErrNoCalendar) {
		t.Errorf("another person's run read: %v", err)
	}
	if _, err := tools.Call(t.Context(), at, "send_mail", input); !errors.Is(err, module.ErrUnknownTool) {
		t.Errorf("an unknown tool: %v", err)
	}
	s.kept.Refuse(c)
	if _, err := tools.Call(t.Context(), at, calendar.FreeBusyTool, input); !google.IsNotConnected(err) {
		t.Errorf("a refused grant: %v", err)
	}
}
