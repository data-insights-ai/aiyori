// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi_test

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/egress/egresstest"
	"github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/google/internal/googleapi"
)

// calledOff is the status of an event called off, in Google's spelling.
const calledOff = "cancelled" //nolint:misspell // Google's spelling

// fakeCalendar answers as Google Calendar does for the token "access".
func fakeCalendar(t *testing.T) *googleapi.Client {
	t.Helper()
	mux := http.NewServeMux()
	auth := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer access" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			next(w, r)
		}
	}
	mux.HandleFunc("GET /calendar/v3/users/me/calendarList", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("minAccessRole") != "owner" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprint(w, `{"items":[
			{"id":"team@group","summary":"Team","selected":true,"timeZone":"Europe/Vienna"},
			{"id":"hidden@group","summary":"Hidden"},
			{"id":"ada@example.org","summary":"ada@example.org","summaryOverride":"Ada","primary":true,"timeZone":"Europe/Vienna"}]}`)
	}))
	mux.HandleFunc("POST /calendar/v3/freeBusy", auth(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		}
		if err := json.UnmarshalRead(r.Body, &body); err != nil || len(body.Items) != 2 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprint(w, `{"calendars":{
			"ada@example.org":{"busy":[{"start":"2026-12-01T10:00:00Z","end":"2026-12-01T11:00:00Z"}]},
			"team@group":{"errors":[{"reason":"notFound"}]}}}`)
	}))
	mux.HandleFunc("GET /calendar/v3/calendars/{id}/events", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != "ada@example.org" || r.URL.Query().Get("singleEvents") != "true" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprint(w, `{"timeZone":"Europe/Vienna","items":[
			{"summary":"Review","start":{"dateTime":"2026-12-01T10:00:00Z"},"end":{"dateTime":"2026-12-01T11:00:00Z"},
			 "attendees":[{"email":"ada@example.org","self":true,"responseStatus":"accepted"},{"email":"Bob@example.org","displayName":"Bob"}]},
			{"summary":"Gone","status":"`+calledOff+`","start":{"dateTime":"2026-12-01T12:00:00Z"},"end":{"dateTime":"2026-12-01T13:00:00Z"}},
			{"summary":"Offsite","transparency":"transparent","start":{"date":"2026-12-02"},"end":{"date":"2026-12-03"}}]}`)
	}))
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	h := egresstest.To(srv).Google(googleapi.Timeout, googleapi.MaxAnswer)
	return googleapi.New(h, googleapi.WithBase(srv.URL))
}

// The calendars are the primary first and those the person shows; free and
// busy times leave out a calendar Google cannot read; events are single
// occurrences without those called off, a whole day in the calendar's zone.
func TestTheCalendarReadsWhatThePersonShows(t *testing.T) {
	c := fakeCalendar(t)
	cals, err := c.Calendars(t.Context(), "access")
	if err != nil || len(cals) != 2 || cals[0].ID != "ada@example.org" || cals[0].Name != "Ada" || !cals[0].Primary || cals[1].Name != "Team" {
		t.Fatalf("%+v %v", cals, err)
	}
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	busy, err := c.FreeBusy(t.Context(), "access", []string{"ada@example.org", "team@group"}, from, from.Add(48*time.Hour))
	if err != nil || len(busy) != 1 || len(busy["ada@example.org"]) != 1 || busy["ada@example.org"][0].Start.Hour() != 10 {
		t.Fatalf("%+v %v", busy, err)
	}
	events, err := c.Events(t.Context(), "access", "ada@example.org", from, from.Add(48*time.Hour))
	if err != nil || len(events) != 2 {
		t.Fatalf("%+v %v", events, err)
	}
	if e := events[0]; e.Title != "Review" || e.Response != "accepted" || e.AllDay ||
		!slices.Equal(e.Attendees, []google.MailAddress{{Name: "Bob", Email: "bob@example.org"}}) {
		t.Errorf("event %+v", e)
	}
	if e := events[1]; !e.AllDay || !e.Free || e.Start.Location().String() != "Europe/Vienna" {
		t.Errorf("whole day %+v", e)
	}
	if _, err := c.Calendars(t.Context(), "revoked"); !errors.Is(err, google.ErrGrantRefused) {
		t.Errorf("a revoked token: %v", err)
	}
}

// The sign-in asks for a further access besides calls and what was granted
// before, and a grant holds an access only with all its scopes.
func TestAccessIsAskedForAndReadBack(t *testing.T) {
	c := fakeCalendar(t)
	p := c.OAuth(app, "https://chat.example.org/connectors/callback", []string{callScope}, google.AccessCalendar)
	want := []string{googleapi.ScopeOpenID, googleapi.ScopeEmail, callScope, googleapi.ScopeCalendarList, googleapi.ScopeFreeBusy}
	if !slices.Equal(p.Scopes, want) || p.AuthParams.Get("include_granted_scopes") != "true" {
		t.Errorf("provider %+v", p)
	}
	granted := c.Granted(strings.Join([]string{callScope, googleapi.ScopeCalendarList, googleapi.ScopeFreeBusy, googleapi.ScopeCalendarEvents}, " "))
	if !slices.Equal(granted, []google.Access{google.AccessCalendar, google.AccessCalendarDetails}) {
		t.Errorf("granted %v", granted)
	}
	if got := c.Granted(callScope + " " + googleapi.ScopeFreeBusy); len(got) != 0 {
		t.Errorf("a part of the calendar's scopes: %v", got)
	}
}
