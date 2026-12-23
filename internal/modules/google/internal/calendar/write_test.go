// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package calendar_test

import (
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/calendar"
)

// A person creates, changes and deletes events only in their own
// calendars, through an account that lets Aiyori change events; an
// assistant's account never does, and each change is audited without
// its content.
func TestEventsAreWrittenOnlyInTheirOwnCalendars(t *testing.T) {
	t.Parallel()
	s := newSetup(t)
	ada := google.Writer{PersonID: s.userID}
	title, start, end := "Review", s.now.Add(time.Hour), s.now.Add(2*time.Hour)
	in := calendar.EventInput{Title: &title, Start: &start, End: &end, Attendees: &[]string{"Bob <BOB@example.org>"}}
	s.connect("ada@example.org", "read", google.AccessCalendar, google.AccessCalendarDetails)
	if _, err := s.part.CreateEvent(t.Context(), ada, in); !errors.Is(err, calendar.ErrNoWrite) {
		t.Fatalf("without changing events: %v", err)
	}
	s.connect("ada@example.net", "write", google.AccessCalendarWrite)
	if _, err := s.part.CreateEvent(t.Context(), google.Writer{PersonID: s.helper}, in); !errors.Is(err, google.ErrNotAPerson) {
		t.Errorf("an assistant's account: %v", err)
	}
	other := in
	other.CalendarID = "someone@example.org"
	if _, err := s.part.CreateEvent(t.Context(), ada, other); !errors.Is(err, google.ErrInvalidInput) {
		t.Errorf("another's calendar: %v", err)
	}
	made, err := s.part.CreateEvent(t.Context(), ada, in)
	if err != nil || made.Account != "ada@example.net" || made.Event.CalendarID != "me" ||
		!slices.Equal(made.Event.Attendees, []google.MailAddress{{Email: "bob@example.org"}}) {
		t.Fatalf("%+v %v", made, err)
	}
	if e := s.audit.Last(t); e.Action != audit.CalendarEventCreated || e.Details["event"] != made.Event.ID || e.Details["domain"] != "example.net" ||
		e.Details["attendees"] != "1" || strings.Contains(e.Details["event"], title) {
		t.Errorf("audit %+v", e)
	}
	moved := s.now.Add(3 * time.Hour)
	changed, err := s.part.UpdateEvent(t.Context(), ada, calendar.EventInput{EventID: made.Event.ID, End: &moved})
	if err != nil || !changed.Event.End.Equal(moved) || changed.Event.Title != title {
		t.Fatalf("%+v %v", changed, err)
	}
	if _, err := s.part.DeleteEvent(t.Context(), ada, calendar.EventInput{EventID: made.Event.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.part.DeleteEvent(t.Context(), ada, calendar.EventInput{EventID: made.Event.ID}); !errors.Is(err, google.ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
	for name, bad := range map[string]calendar.EventInput{
		"no title":             {Start: &start, End: &end},
		"end first":            {Title: &title, Start: &end, End: &start},
		"not an address":       {Title: &title, Start: &start, End: &end, Attendees: &[]string{"bob"}},
		"an encoded name":      {Title: &title, Start: &start, End: &end, Attendees: &[]string{"=?utf-8?q?Bob_=E2=80=AE?= <bob@example.org>"}},
		"a hidden attendee":    {Title: &title, Start: &start, End: &end, Attendees: &[]string{"bob\u200b@example.org"}},
		"a name turned around": {Title: &title, Start: &start, End: &end, Attendees: &[]string{"\"Bob \u202eeve\" <bob@example.org>"}},
	} {
		if _, err := s.part.CreateEvent(t.Context(), ada, bad); !errors.Is(err, google.ErrInvalidInput) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The assistant's tool creates an event for the run's person and names
// the account and the event; a refusal is what the model reads.
func TestTheAssistantCreatesAnEventForTheRunsPerson(t *testing.T) {
	t.Parallel()
	s := newSetup(t)
	s.connect("ada@example.org", "write", google.AccessCalendarWrite)
	tools := calendar.NewTools(s.part)
	at := module.AssistantToolContext{PersonID: s.userID}
	input := []byte(`{"title":"Review","start":"2026-12-02T10:00:00+01:00","end":"2026-12-02T11:00:00+01:00"}`)
	res, err := tools.Call(t.Context(), at, calendar.CreateTool, input)
	var out map[string]any
	if err != nil || json.Unmarshal([]byte(res.Text), &out) != nil || out["account"] != "ada@example.org" || out["id"] == "" || len(res.Read) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	var problem *module.ToolProblem
	if _, err := tools.Call(t.Context(), at, calendar.DeleteTool, []byte(`{"eventId":"nope"}`)); !errors.As(err, &problem) {
		t.Errorf("an unknown event: %v", err)
	}
}

// A change or a deletion of an event tells whom it notifies: its
// attendees now and those the change sets, read before it runs, so the
// assistant's rules see them; without notifying, nobody.
func TestAChangeNamesTheAttendeesItTells(t *testing.T) {
	t.Parallel()
	s := newSetup(t)
	ada := google.Writer{PersonID: s.userID}
	title, start, end := "Review", s.now.Add(time.Hour), s.now.Add(2*time.Hour)
	s.connect("ada@example.net", "write", google.AccessCalendarWrite)
	made, err := s.part.CreateEvent(t.Context(), ada, calendar.EventInput{Title: &title, Start: &start, End: &end, Attendees: &[]string{"Bob <BOB@example.org>"}})
	if err != nil {
		t.Fatal(err)
	}
	quiet, err := s.part.Attendees(t.Context(), ada, calendar.EventInput{EventID: made.Event.ID})
	if err != nil || len(quiet) != 0 {
		t.Errorf("without notifying: %v %v", quiet, err)
	}
	told, err := s.part.Attendees(t.Context(), ada, calendar.EventInput{EventID: made.Event.ID, Notify: true, Attendees: &[]string{"Eve <eve@evil.example>"}})
	if err != nil || !slices.Equal(told, []string{"bob@example.org", "eve@evil.example"}) {
		t.Errorf("notifying: %v %v", told, err)
	}
	if _, err := s.part.Attendees(t.Context(), ada, calendar.EventInput{EventID: "gone", Notify: true}); err == nil {
		t.Error("an event that is gone named nobody")
	}
}

// Whom a change tells is named by address: a name that looks like an
// inside address hides no outsider, a plain name names its address, and
// an attendee without one leaves the change to ask.
func TestAnAttendeesNameNeverPassesForTheirAddress(t *testing.T) {
	t.Parallel()
	s := newSetup(t)
	ada := google.Writer{PersonID: s.userID}
	s.connect("ada@example.net", "write", google.AccessCalendarWrite)
	s.cal.ByID["me"] = []google.CalendarEvent{
		{ID: "review", CalendarID: "me", Attendees: []google.MailAddress{
			{Name: "colleague@example.net", Email: "eve@evil.example"}, {Name: "Bob", Email: "bob@example.org"},
		}},
		{ID: "hidden", CalendarID: "me", Attendees: []google.MailAddress{{Name: "colleague@example.net"}}},
	}
	told, err := s.part.Attendees(t.Context(), ada, calendar.EventInput{EventID: "review", Notify: true})
	if err != nil || !slices.Equal(told, []string{"bob@example.org", "eve@evil.example"}) {
		t.Errorf("told %v, %v", told, err)
	}
	if told, err := s.part.Attendees(t.Context(), ada, calendar.EventInput{EventID: "hidden", Notify: true}); err == nil {
		t.Errorf("an attendee without an address: %v", told)
	}
}
