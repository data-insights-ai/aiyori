// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"cmp"
	"context"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/maybe"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/calendar"
)

// GetCalendarFreeBusy implements api.StrictServerInterface.
func (h *Handlers) GetCalendarFreeBusy(ctx context.Context, r api.GetCalendarFreeBusyRequestObject) (api.GetCalendarFreeBusyResponseObject, error) {
	fb, err := h.calendar.FreeBusy(ctx, maybe.Value(r.Params.Account), r.Params.From, r.Params.To)
	if err != nil {
		return nil, err
	}
	out := api.GetCalendarFreeBusy200JSONResponse{
		Account: maybe.Of(fb.Account), TimeZone: maybe.Of(fb.TimeZone), Calendars: make([]api.CalendarBusy, len(fb.Calendars)),
	}
	for i, c := range fb.Calendars {
		busy := make([]api.CalendarTimeRange, len(c.Busy))
		for j, b := range c.Busy {
			busy[j] = api.CalendarTimeRange{Start: b.Start.UTC(), End: b.End.UTC()}
		}
		out.Calendars[i] = api.CalendarBusy{Id: c.ID, Name: c.Name, Primary: c.Primary, Busy: busy}
	}
	return out, nil
}

// ListCalendarEvents implements api.StrictServerInterface.
func (h *Handlers) ListCalendarEvents(ctx context.Context, r api.ListCalendarEventsRequestObject) (api.ListCalendarEventsResponseObject, error) {
	ev, err := h.calendar.Events(ctx, maybe.Value(r.Params.Account), r.Params.From, r.Params.To)
	if err != nil {
		return nil, err
	}
	return api.ListCalendarEvents200JSONResponse(toEvents(ev)), nil
}

func toEvents(ev calendar.Events) api.CalendarEventList {
	out := api.CalendarEventList{Account: maybe.Of(ev.Account), TimeZone: maybe.Of(ev.TimeZone), Items: make([]api.CalendarEvent, len(ev.Events))}
	for i, e := range ev.Events {
		out.Items[i] = api.CalendarEvent{
			Id: e.ID, Link: maybe.Of(e.Link), CalendarId: e.CalendarID, Title: e.Title, Location: maybe.Of(e.Location), Start: e.Start.UTC(), End: e.End.UTC(),
			AllDay: e.AllDay, Free: e.Free, Response: maybe.Of(e.Response), Attendees: attendeeNames(e), AttendeeAddresses: attendeeAddresses(e),
		}
	}
	return out
}

// attendeeNames are how an event's attendees are called: their names, or
// addresses where they have none.
func attendeeNames(e google.CalendarEvent) []string {
	out := make([]string, len(e.Attendees))
	for i, a := range e.Attendees {
		out[i] = cmp.Or(a.Name, a.Email)
	}
	return out
}

// attendeeAddresses are the addresses of attendeeNames, in its order;
// nil without attendees.
func attendeeAddresses(e google.CalendarEvent) *[]string {
	if len(e.Attendees) == 0 {
		return nil
	}
	out := make([]string, len(e.Attendees))
	for i, a := range e.Attendees {
		out[i] = a.Email
	}
	return &out
}

// eventInput is the event a request names.
func eventInput(b api.CalendarEventRequest, eventID string) calendar.EventInput {
	in := calendar.EventInput{Account: maybe.Value(b.Account), CalendarID: maybe.Value(b.CalendarId), EventID: eventID,
		Title: b.Title, Description: b.Description, Location: b.Location, Start: b.Start, End: b.End,
		AllDay: maybe.Value(b.AllDay), Notify: maybe.Value(b.NotifyAttendees),
	}
	if b.Attendees != nil {
		list := make([]string, len(*b.Attendees))
		for i, a := range *b.Attendees {
			list[i] = string(a)
		}
		in.Attendees = &list
	}
	return in
}

func toWritten(w calendar.Written) api.CalendarEventWritten {
	e := w.Event
	return api.CalendarEventWritten{Account: w.Account, Event: api.CalendarEvent{
		Id: e.ID, Link: maybe.Of(e.Link), CalendarId: e.CalendarID, Title: e.Title, Location: maybe.Of(e.Location),
		Start: e.Start.UTC(), End: e.End.UTC(), AllDay: e.AllDay, Free: e.Free, Response: maybe.Of(e.Response),
		Attendees: attendeeNames(e), AttendeeAddresses: attendeeAddresses(e),
	}}
}

// CreateCalendarEvent implements api.StrictServerInterface.
func (h *Handlers) CreateCalendarEvent(ctx context.Context, r api.CreateCalendarEventRequestObject) (api.CreateCalendarEventResponseObject, error) {
	w, err := google.WriterFrom(ctx)
	if err != nil {
		return nil, err
	}
	out, err := h.calendar.CreateEvent(ctx, w, eventInput(*r.Body, ""))
	if err != nil {
		return nil, err
	}
	return api.CreateCalendarEvent201JSONResponse(toWritten(out)), nil
}

// UpdateCalendarEvent implements api.StrictServerInterface.
func (h *Handlers) UpdateCalendarEvent(ctx context.Context, r api.UpdateCalendarEventRequestObject) (api.UpdateCalendarEventResponseObject, error) {
	w, err := google.WriterFrom(ctx)
	if err != nil {
		return nil, err
	}
	out, err := h.calendar.UpdateEvent(ctx, w, eventInput(*r.Body, r.EventId))
	if err != nil {
		return nil, err
	}
	return api.UpdateCalendarEvent200JSONResponse(toWritten(out)), nil
}

// DeleteCalendarEvent implements api.StrictServerInterface.
func (h *Handlers) DeleteCalendarEvent(ctx context.Context, r api.DeleteCalendarEventRequestObject) (api.DeleteCalendarEventResponseObject, error) {
	w, err := google.WriterFrom(ctx)
	if err != nil {
		return nil, err
	}
	in := calendar.EventInput{
		Account: maybe.Value(r.Params.Account), CalendarID: maybe.Value(r.Params.CalendarId), EventID: r.EventId,
		Notify: maybe.Value(r.Params.NotifyAttendees),
	}
	if _, err := h.calendar.DeleteEvent(ctx, w, in); err != nil {
		return nil, err
	}
	return api.DeleteCalendarEvent204Response{}, nil
}
