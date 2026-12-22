// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googletest

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// Calendar is a person's calendars in memory, a google.Calendars: it
// answers an access token Users knows, with the busy times and events
// (ByID) of each calendar that fall in a range, and records what was read
// (Reads).
type Calendar struct {
	// Users are the accounts of the access tokens it knows.
	Users map[string]string
	Shown []google.Calendar
	Busy  map[string][]google.Busy
	ByID  map[string][]google.CalendarEvent
	mu    sync.Mutex
	reads []string
}

// NewCalendar returns a primary calendar "me" in Europe/Vienna and a
// shown one "team", without times, for no token yet (Users).
func NewCalendar() *Calendar {
	return &Calendar{
		Users: map[string]string{},
		Shown: []google.Calendar{
			{ID: "me", Name: "Ada", Primary: true, TimeZone: "Europe/Vienna"},
			{ID: "team", Name: "Team", TimeZone: "Europe/Vienna"},
		},
		Busy: map[string][]google.Busy{}, ByID: map[string][]google.CalendarEvent{},
	}
}

func (c *Calendar) known(access, what string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.Users[access]; !ok {
		return google.ErrGrantRefused
	}
	c.reads = append(c.reads, what)
	return nil
}

// Reads lists what was read and written: "calendars", "freebusy",
// "events:<id>", "create:<calendar>", "update:<calendar>/<event>",
// "delete:<calendar>/<event>" and "event:<calendar>/<event>".
func (c *Calendar) Reads() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.reads)
}

// Calendars implements google.Calendars.
func (c *Calendar) Calendars(_ context.Context, access string) ([]google.Calendar, error) {
	return slices.Clone(c.Shown), c.known(access, "calendars")
}

// FreeBusy implements google.Calendars.
func (c *Calendar) FreeBusy(_ context.Context, access string, ids []string, from, to time.Time) (map[string][]google.Busy, error) {
	if err := c.known(access, "freebusy"); err != nil {
		return nil, err
	}
	out := map[string][]google.Busy{}
	for _, id := range ids {
		out[id] = []google.Busy{}
		for _, b := range c.Busy[id] {
			if b.End.After(from) && b.Start.Before(to) {
				out[id] = append(out[id], b)
			}
		}
	}
	return out, nil
}

// Events implements google.Calendars.
func (c *Calendar) Events(_ context.Context, access, id string, from, to time.Time) ([]google.CalendarEvent, error) {
	if err := c.known(access, "events:"+id); err != nil {
		return nil, err
	}
	var out []google.CalendarEvent
	for _, e := range c.ByID[id] {
		if e.End.After(from) && e.Start.Before(to) {
			out = append(out, e)
		}
	}
	return out, nil
}

// CreateEvent implements google.CalendarWriter: the event, with an id,
// in ByID; recorded as "create:<calendar>".
func (c *Calendar) CreateEvent(_ context.Context, access, calendarID string, e google.EventChange) (google.CalendarEvent, error) {
	if err := c.known(access, "create:"+calendarID); err != nil {
		return google.CalendarEvent{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ev := apply(google.CalendarEvent{ID: fmt.Sprintf("e%d", len(c.reads)), CalendarID: calendarID}, e)
	ev.Link = "https://calendar.google.com/event?eid=" + ev.ID
	c.ByID[calendarID] = append(c.ByID[calendarID], ev)
	return ev, nil
}

// UpdateEvent implements google.CalendarWriter.
func (c *Calendar) UpdateEvent(_ context.Context, access, calendarID, eventID string, e google.EventChange) (google.CalendarEvent, error) {
	if err := c.known(access, "update:"+calendarID+"/"+eventID); err != nil {
		return google.CalendarEvent{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	i := slices.IndexFunc(c.ByID[calendarID], func(ev google.CalendarEvent) bool { return ev.ID == eventID })
	if i < 0 {
		return google.CalendarEvent{}, google.ErrNotFound
	}
	c.ByID[calendarID][i] = apply(c.ByID[calendarID][i], e)
	return c.ByID[calendarID][i], nil
}

// DeleteEvent implements google.CalendarWriter.
func (c *Calendar) DeleteEvent(_ context.Context, access, calendarID, eventID string, _ bool) error {
	if err := c.known(access, "delete:"+calendarID+"/"+eventID); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(c.ByID[calendarID])
	c.ByID[calendarID] = slices.DeleteFunc(c.ByID[calendarID], func(ev google.CalendarEvent) bool { return ev.ID == eventID })
	if len(c.ByID[calendarID]) == n {
		return google.ErrNotFound
	}
	return nil
}

// apply sets what e sets on ev.
func apply(ev google.CalendarEvent, e google.EventChange) google.CalendarEvent {
	if e.Title != nil {
		ev.Title = *e.Title
	}
	if e.Location != nil {
		ev.Location = *e.Location
	}
	if e.Start != nil {
		ev.Start = *e.Start
	}
	if e.End != nil {
		ev.End = *e.End
	}
	if e.Attendees != nil {
		ev.Attendees = nil
		for _, a := range *e.Attendees {
			ev.Attendees = append(ev.Attendees, google.MailAddress{Email: a})
		}
	}
	ev.AllDay = e.AllDay
	return ev
}

var (
	_ google.Calendars      = (*Calendar)(nil)
	_ google.CalendarWriter = (*Calendar)(nil)
)

// Event implements google.CalendarWriter.
func (c *Calendar) Event(_ context.Context, access, calendarID, eventID string) (google.CalendarEvent, error) {
	if err := c.known(access, "event:"+calendarID+"/"+eventID); err != nil {
		return google.CalendarEvent{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	i := slices.IndexFunc(c.ByID[calendarID], func(ev google.CalendarEvent) bool { return ev.ID == eventID })
	if i < 0 {
		return google.CalendarEvent{}, google.ErrNotFound
	}
	return c.ByID[calendarID][i], nil
}
