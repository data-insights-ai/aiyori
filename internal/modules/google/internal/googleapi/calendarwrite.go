// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// eventFields are the fields of an event Google answers a change with.
const eventFields = "id,htmlLink,summary,location,status,transparency,start,end,attendees(email,displayName,self,responseStatus)"

// CreateEvent implements google.CalendarWriter: events.insert in the
// calendar, inviting its attendees only when e says so.
func (c *Client) CreateEvent(ctx context.Context, access, calendarID string, e google.EventChange) (google.CalendarEvent, error) {
	return c.writeEvent(ctx, http.MethodPost, access, c.eventsURL(calendarID, "", e.Notify), calendarID, e, nil)
}

// UpdateEvent implements google.CalendarWriter: events.patch with the
// fields e sets. The attendees Google gets replace all it had, with their
// answers, so those e keeps go back as they are, and so does the person,
// whom e never names.
func (c *Client) UpdateEvent(ctx context.Context, access, calendarID, eventID string, e google.EventChange) (google.CalendarEvent, error) {
	var now struct {
		Attendees []map[string]any `json:"attendees"`
	}
	if e.Attendees != nil {
		if err := c.get(ctx, access, c.eventURL(calendarID, eventID, "attendees"), &now); err != nil {
			return google.CalendarEvent{}, err
		}
	}
	return c.writeEvent(ctx, http.MethodPatch, access, c.eventsURL(calendarID, eventID, e.Notify), calendarID, e, now.Attendees)
}

// DeleteEvent implements google.CalendarWriter.
func (c *Client) DeleteEvent(ctx context.Context, access, calendarID, eventID string, notify bool) error {
	return c.change(ctx, http.MethodDelete, access, c.eventsURL(calendarID, eventID, notify), nil, nil)
}

// eventsURL is the events of calendarID, or one of them, telling the
// attendees of a change only when notify.
func (c *Client) eventsURL(calendarID, eventID string, notify bool) string {
	target := c.www + calendarAPI + "/calendars/" + url.PathEscape(calendarID) + "/events"
	if eventID != "" {
		target += "/" + url.PathEscape(eventID)
	}
	updates := "none"
	if notify {
		updates = "all"
	}
	return target + "?" + url.Values{"sendUpdates": {updates}, "fields": {eventFields}}.Encode()
}

func (c *Client) writeEvent(
	ctx context.Context, method, access, target, calendarID string, e google.EventChange, attending []map[string]any,
) (google.CalendarEvent, error) {
	body, err := json.Marshal(eventBody(e, attending))
	if err != nil {
		return google.CalendarEvent{}, err
	}
	var out eventItem
	if err := c.change(ctx, method, access, target, body, &out); err != nil {
		return google.CalendarEvent{}, err
	}
	loc := time.UTC
	if e.Start != nil {
		loc = e.Start.Location()
	}
	return out.event(calendarID, loc), nil
}

// eventBody is the fields e sets in Google's form: a whole day's dates,
// else times; an empty list of attendees clears them. attending are the
// event's attendees now, as Google gave them.
func eventBody(e google.EventChange, attending []map[string]any) map[string]any {
	b := map[string]any{}
	set := func(name string, v *string) {
		if v != nil {
			b[name] = *v
		}
	}
	set("summary", e.Title)
	set("description", e.Description)
	set("location", e.Location)
	at := func(t time.Time) map[string]any {
		if e.AllDay {
			return map[string]any{"date": t.Format(time.DateOnly), "dateTime": nil}
		}
		return map[string]any{"dateTime": t.Format(time.RFC3339), "date": nil}
	}
	if e.Start != nil {
		b["start"] = at(*e.Start)
	}
	if e.End != nil {
		b["end"] = at(*e.End)
	}
	if e.Attendees != nil {
		b["attendees"] = attendeesFor(*e.Attendees, attending)
	}
	return b
}

// attendeesFor are the attendees at addresses, those attending now as
// they are, after the person's own entry.
func attendeesFor(addresses []string, attending []map[string]any) []map[string]any {
	list := []map[string]any{}
	if len(addresses) == 0 {
		return list
	}
	known := map[string]map[string]any{}
	for _, a := range attending {
		email, _ := a["email"].(string)
		if self, _ := a["self"].(bool); self {
			list = append(list, a)
			// Named again, the person is on the list already.
			addresses = slices.DeleteFunc(slices.Clone(addresses), func(to string) bool { return strings.EqualFold(to, email) })
			continue
		}
		known[strings.ToLower(email)] = a
	}
	for _, to := range addresses {
		if a, ok := known[strings.ToLower(to)]; ok {
			list = append(list, a)
			continue
		}
		list = append(list, map[string]any{"email": to})
	}
	return list
}

var _ google.CalendarWriter = (*Client)(nil)

// Event implements google.CalendarWriter: events.get, with the fields a
// change answers with.
func (c *Client) Event(ctx context.Context, access, calendarID, eventID string) (google.CalendarEvent, error) {
	var out eventItem
	if err := c.get(ctx, access, c.eventURL(calendarID, eventID, eventFields), &out); err != nil {
		return google.CalendarEvent{}, err
	}
	return out.event(calendarID, time.UTC), nil
}

// eventURL reads fields of an event.
func (c *Client) eventURL(calendarID, eventID, fields string) string {
	return c.www + calendarAPI + "/calendars/" + url.PathEscape(calendarID) + "/events/" + url.PathEscape(eventID) +
		"?" + url.Values{"fields": {fields}}.Encode()
}
