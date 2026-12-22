// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package calendar

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// The tools' names (google.AssistantToolSpecs).
const (
	FreeBusyTool = google.ToolCalendarFreeBusy
	EventsTool   = google.ToolCalendarEvents
	CreateTool   = google.ToolCalendarCreate
	UpdateTool   = google.ToolCalendarUpdate
	DeleteTool   = google.ToolCalendarDelete
)

// Tools are the calendar's tools, which the connectors module offers a
// run of a person who connected a calendar (Google, a built-in
// connector there) and the module's provider calls.
type Tools struct{ s *Service }

// NewTools offers the calendar through s.
func NewTools(s *Service) Tools { return Tools{s} }

// rangeIn is a tool's input.
type rangeIn struct {
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	Account string    `json:"account"`
}

// Call calls one of the tools for the run's person, in the account the
// input names (their first with a calendar when it names none), and
// names that account in the result; module.ErrUnknownTool for another
// tool.
func (t Tools) Call(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) (module.ToolResult, error) {
	var in rangeIn
	switch name {
	case CreateTool, UpdateTool, DeleteTool:
		return t.write(ctx, at, name, input)
	case FreeBusyTool, EventsTool:
	default:
		return module.ToolResult{}, module.ErrUnknownTool
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return module.ToolResult{}, explained(google.Invalid("input", "from and to as RFC 3339 times"))
	}
	var out any
	var err error
	if name == FreeBusyTool {
		out, err = t.s.FreeBusyOf(ctx, at.PersonID, in.Account, in.From, in.To)
	} else {
		out, err = t.s.EventsOf(ctx, at.PersonID, in.Account, in.From, in.To)
	}
	if err != nil {
		return module.ToolResult{}, explained(err)
	}
	b, err := json.Marshal(shown(out))
	source := module.ToolSource{Name: "calendar " + in.From.Format(time.DateOnly) + " – " + in.To.Format(time.DateOnly)}
	return module.ToolResult{Text: string(b), Read: []module.ToolSource{source}}, err
}

// explained is err as the model may read it: a wrong input, what the
// person must do first (no calendar, not connected), an event Google does
// not know, or a change only a person makes; any other error stays the
// api's to log.
func explained(err error) error {
	if errors.Is(err, google.ErrInvalidInput) || errors.Is(err, google.ErrConflict) ||
		errors.Is(err, google.ErrNotFound) || errors.Is(err, google.ErrForbidden) {
		return &module.ToolProblem{Err: err}
	}
	return err
}

// shown is a result as the model reads it.
func shown(v any) any {
	switch r := v.(type) {
	case FreeBusy:
		cals := make([]map[string]any, len(r.Calendars))
		for i, c := range r.Calendars {
			busy := make([][2]time.Time, len(c.Busy))
			for j, b := range c.Busy {
				busy[j] = [2]time.Time{b.Start, b.End}
			}
			cals[i] = map[string]any{"calendar": c.Name, "primary": c.Primary, "busy": busy}
		}
		return map[string]any{"account": r.Account, "timeZone": r.TimeZone, "calendars": cals}
	case Events:
		names := map[string]string{}
		for _, c := range r.Calendars {
			names[c.ID] = c.Name
		}
		events := make([]map[string]any, len(r.Events))
		for i, e := range r.Events {
			events[i] = map[string]any{
				"id": e.ID, "calendarId": e.CalendarID, "calendar": names[e.CalendarID], "link": e.Link, "title": e.Title,
				"start": e.Start, "end": e.End, "allDay": e.AllDay,
				"free": e.Free, "location": e.Location, "attendees": attendeesOf(e), "response": e.Response,
			}
		}
		return map[string]any{"account": r.Account, "timeZone": r.TimeZone, "events": events}
	}
	return v
}

// attendeesOf are an event's attendees as the model reads them: with the
// address a change names each by.
func attendeesOf(e google.CalendarEvent) []map[string]string {
	out := make([]map[string]string, len(e.Attendees))
	for i, a := range e.Attendees {
		out[i] = map[string]string{"name": a.Name, "address": a.Email}
	}
	return out
}

// eventIn is a writing tool's input.
type eventIn struct {
	Account     string     `json:"account"`
	CalendarID  string     `json:"calendarId"`
	EventID     string     `json:"eventId"`
	Title       *string    `json:"title"`
	Description *string    `json:"description"`
	Location    *string    `json:"location"`
	Start       *time.Time `json:"start"`
	End         *time.Time `json:"end"`
	AllDay      bool       `json:"allDay"`
	Attendees   *[]string  `json:"attendees"`
	Notify      bool       `json:"notifyAttendees"`
}

// Input is the event the tool's input names.
func (in eventIn) Input() EventInput {
	return EventInput{Account: in.Account, CalendarID: in.CalendarID, EventID: in.EventID,
		Title: in.Title, Description: in.Description, Location: in.Location, Start: in.Start, End: in.End,
		AllDay: in.AllDay, Attendees: in.Attendees, Notify: in.Notify,
	}
}

// write creates, changes or deletes an event for the run's person, who
// confirmed the call (the assistant module asks them first).
func (t Tools) write(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) (module.ToolResult, error) {
	var in eventIn
	if err := json.Unmarshal(input, &in); err != nil {
		return module.ToolResult{}, explained(google.Invalid("input", "start and end as RFC 3339 times, attendees as addresses"))
	}
	w := google.ToolWriter(at)
	var out Written
	var err error
	switch name {
	case CreateTool:
		out, err = t.s.CreateEvent(ctx, w, in.Input())
	case UpdateTool:
		out, err = t.s.UpdateEvent(ctx, w, in.Input())
	default:
		out, err = t.s.DeleteEvent(ctx, w, in.Input())
	}
	if err != nil {
		return module.ToolResult{}, explained(err)
	}
	e := out.Event
	shown := map[string]any{"account": out.Account, "id": e.ID, "calendarId": e.CalendarID, "link": e.Link}
	if name == DeleteTool {
		shown["deleted"] = true
	} else {
		shown["title"], shown["start"], shown["end"], shown["allDay"] = e.Title, e.Start, e.End, e.AllDay
	}
	b, err := json.Marshal(shown)
	var read []module.ToolSource
	if e.Link != "" {
		read = []module.ToolSource{{Name: e.Title, Link: e.Link}}
	}
	return module.ToolResult{Text: string(b), Read: read}, err
}

// Recipients implements module.AssistantRecipients: whom a change or a
// deletion of an event tells (Attendees); a new event's attendees are its
// input's. module.ErrUnknownTool for another tool.
func (t Tools) Recipients(ctx context.Context, at module.AssistantToolContext, name string, input jsontext.Value) ([]string, error) {
	if name != UpdateTool && name != DeleteTool {
		return nil, module.ErrUnknownTool
	}
	var in eventIn
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, explained(google.Invalid("input", "start and end as RFC 3339 times, attendees as addresses"))
	}
	out, err := t.s.Attendees(ctx, google.ToolWriter(at), in.Input())
	if err != nil {
		return nil, explained(err)
	}
	return out, nil
}
