// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// Google Calendar's scopes: the calendars' list and their free and busy
// times, and, only when the person chooses it, their events with titles
// and attendees.
const (
	ScopeCalendarList   = "https://www.googleapis.com/auth/calendar.calendarlist.readonly"
	ScopeFreeBusy       = "https://www.googleapis.com/auth/calendar.freebusy"
	ScopeCalendarEvents = "https://www.googleapis.com/auth/calendar.events.readonly"
	// ScopeCalendarWrite reads and changes the events of every calendar
	// the person can edit; Aiyori changes only those of the calendars they
	// own and show.
	ScopeCalendarWrite = "https://www.googleapis.com/auth/calendar.events"
)

// calendarAPI is Google Calendar's base path.
const calendarAPI = "/calendar/v3"

// calledOff is the status of an event called off, in Google's spelling.
const calledOff = "cancelled" //nolint:misspell // Google's spelling

// maxEvents bounds the events read of one calendar in one range.
const maxEvents = 250

// listed is calendarList.list's answer, the fields Aiyori asks for.
type listed struct {
	Items []struct {
		ID       string `json:"id"`
		Summary  string `json:"summary"`
		Override string `json:"summaryOverride"`
		Primary  bool   `json:"primary"`
		Selected bool   `json:"selected"`
		TimeZone string `json:"timeZone"`
	} `json:"items"`
}

// Calendars implements google.Calendars: the person's primary calendar
// and the others they own and show in Google Calendar, primary first:
// a colleague's or a room's calendar they show is not their time.
func (c *Client) Calendars(ctx context.Context, access string) ([]google.Calendar, error) {
	q := url.Values{"minAccessRole": {"owner"}, "fields": {"items(id,summary,summaryOverride,primary,selected,timeZone)"}}
	var l listed
	if err := c.get(ctx, access, c.www+calendarAPI+"/users/me/calendarList?"+q.Encode(), &l); err != nil {
		return nil, err
	}
	var out []google.Calendar
	for _, i := range l.Items {
		if !i.Primary && !i.Selected {
			continue
		}
		name := i.Summary
		if i.Override != "" {
			name = i.Override
		}
		out = append(out, google.Calendar{ID: i.ID, Name: name, Primary: i.Primary, TimeZone: i.TimeZone})
	}
	slices.SortStableFunc(out, func(a, b google.Calendar) int {
		switch {
		case a.Primary == b.Primary:
			return 0
		case a.Primary:
			return -1
		}
		return 1
	})
	return out, nil
}

// freeBusyAnswer is freeBusy.query's answer.
type freeBusyAnswer struct {
	Calendars map[string]struct {
		Busy []struct {
			Start time.Time `json:"start"`
			End   time.Time `json:"end"`
		} `json:"busy"`
		Errors []struct {
			Reason string `json:"reason"`
		} `json:"errors"`
	} `json:"calendars"`
}

// FreeBusy implements google.Calendars: the busy times of the calendars
// ids between from and to; a calendar Google cannot read is left out.
func (c *Client) FreeBusy(ctx context.Context, access string, ids []string, from, to time.Time) (map[string][]google.Busy, error) {
	items := make([]map[string]string, len(ids))
	for i, id := range ids {
		items[i] = map[string]string{"id": id}
	}
	body, err := json.Marshal(map[string]any{"timeMin": from.UTC(), "timeMax": to.UTC(), "items": items})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.www+calendarAPI+"/freeBusy", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json")
	var a freeBusyAnswer
	if err := c.do(req, &a); err != nil {
		return nil, err
	}
	out := map[string][]google.Busy{}
	for id, cal := range a.Calendars {
		if len(cal.Errors) > 0 {
			continue
		}
		busy := make([]google.Busy, len(cal.Busy))
		for i, b := range cal.Busy {
			busy[i] = google.Busy{Start: b.Start, End: b.End}
		}
		out[id] = busy
	}
	return out, nil
}

// eventTime is an event's start or end: a time, or a date for a whole day.
type eventTime struct {
	DateTime time.Time `json:"dateTime,omitzero"`
	Date     string    `json:"date"`
}

// at is t as a time: a whole day starts at midnight in loc.
func (t eventTime) at(loc *time.Location) (time.Time, bool) {
	if !t.DateTime.IsZero() {
		return t.DateTime, false
	}
	d, _ := time.ParseInLocation(time.DateOnly, t.Date, loc)
	return d, true
}

// eventsAnswer is events.list's answer, the fields Aiyori asks for.
type eventsAnswer struct {
	TimeZone string      `json:"timeZone"`
	Items    []eventItem `json:"items"`
}

// eventItem is an event as Google answers it, the fields Aiyori asks for.
type eventItem struct {
	ID           string    `json:"id"`
	Link         string    `json:"htmlLink"`
	Summary      string    `json:"summary"`
	Location     string    `json:"location"`
	Status       string    `json:"status"`
	Transparency string    `json:"transparency"`
	Start        eventTime `json:"start"`
	End          eventTime `json:"end"`
	Attendees    []struct {
		Email       string `json:"email"`
		DisplayName string `json:"displayName"`
		Self        bool   `json:"self"`
		Response    string `json:"responseStatus"`
	} `json:"attendees"`
}

// Events implements google.Calendars: the events of calendar id between
// from and to, single occurrences in their order, without those called off.
func (c *Client) Events(ctx context.Context, access, id string, from, to time.Time) ([]google.CalendarEvent, error) {
	q := url.Values{
		"timeMin": {from.UTC().Format(time.RFC3339)}, "timeMax": {to.UTC().Format(time.RFC3339)},
		"singleEvents": {"true"}, "orderBy": {"startTime"}, "maxResults": {"250"},
		"fields": {"timeZone,items(id,htmlLink,summary,location,status,transparency,start,end,attendees(email,displayName,self,responseStatus))"},
	}
	var a eventsAnswer
	if err := c.get(ctx, access, c.www+calendarAPI+"/calendars/"+url.PathEscape(id)+"/events?"+q.Encode(), &a); err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(a.TimeZone)
	if err != nil {
		loc = time.UTC
	}
	out := make([]google.CalendarEvent, 0, min(len(a.Items), maxEvents))
	for _, i := range a.Items[:min(len(a.Items), maxEvents)] {
		if i.Status == calledOff {
			continue
		}
		out = append(out, i.event(id, loc))
	}
	return out, nil
}

// event is i of calendar id, a whole day's dates in loc.
func (i eventItem) event(id string, loc *time.Location) google.CalendarEvent {
	e := google.CalendarEvent{ID: i.ID, Link: i.Link, CalendarID: id, Title: i.Summary, Location: i.Location, Free: i.Transparency == "transparent"}
	e.Start, e.AllDay = i.Start.at(loc)
	e.End, _ = i.End.at(loc)
	for _, at := range i.Attendees {
		if at.Self {
			e.Response = at.Response
			continue
		}
		e.Attendees = append(e.Attendees, google.MailAddress{Name: at.DisplayName, Email: strings.ToLower(at.Email)})
	}
	return e
}

var _ google.Calendars = (*Client)(nil)
