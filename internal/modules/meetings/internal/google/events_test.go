// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/google"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/google/push"
)

const (
	topic   = "projects/aiyori-test/topics/meet-events"
	expires = "2026-12-08T09:00:00Z"
)

// workspaceEvents is Google's Workspace Events API for the person whose
// token is "access": a subscription per space, created once (409 after),
// listed by its filter and renewed with ttl 0.
func workspaceEvents(t *testing.T, bodies *[]map[string]any) func(*http.ServeMux) {
	return func(mux *http.ServeMux) {
		created := map[string]bool{}
		mux.HandleFunc("POST /v1/subscriptions", func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			raw, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(raw, &body); err != nil || r.Header.Get("Authorization") != "Bearer access" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			*bodies = append(*bodies, body)
			target, _ := body["targetResource"].(string)
			if created[target] {
				w.WriteHeader(http.StatusConflict)
				return
			}
			created[target] = true
			_, _ = fmt.Fprintf(w, `{"done":true,"response":{"name":"subscriptions/meet-abc","expireTime":%q}}`, expires)
		})
		mux.HandleFunc("GET /v1/subscriptions", func(w http.ResponseWriter, r *http.Request) {
			want := `event_types:"` + google.TranscriptReady + `" AND target_resource="//meet.googleapis.com/spaces/abc"`
			if r.URL.Query().Get("filter") != want {
				t.Errorf("filter %q", r.URL.Query().Get("filter"))
			}
			_, _ = fmt.Fprintf(w, `{"subscriptions":[{"name":"subscriptions/meet-abc","expireTime":%q}]}`, expires)
		})
		mux.HandleFunc("PATCH /v1/subscriptions/{id}", func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			switch {
			case r.PathValue("id") != "meet-abc":
				w.WriteHeader(http.StatusNotFound)
			case r.URL.Query().Get("updateMask") != "ttl" || string(raw) != `{"ttl":"0s"}`:
				w.WriteHeader(http.StatusBadRequest)
			default:
				_, _ = fmt.Fprint(w, `{"done":true,"response":{"name":"subscriptions/meet-abc","expireTime":"2026-12-09T09:00:00Z"}}`)
			}
		})
	}
}

// A call's space is subscribed to once per person, its transcripts
// published to the topic; asking again finds the subscription Google
// has, renewing extends it, and one that lapsed is gone.
func TestACallsSpaceIsSubscribedOnceAndRenewed(t *testing.T) {
	var bodies []map[string]any
	c, _, _ := fakeGoogle(t, "", workspaceEvents(t, &bodies))
	as := meetings.Actor{Access: "access"}
	end, _ := time.Parse(time.RFC3339, expires)
	for range 2 {
		sub, err := c.Subscribe(t.Context(), as, "spaces/abc", topic)
		if err != nil || sub.Name != "subscriptions/meet-abc" || !sub.Expires.Equal(end) {
			t.Fatalf("%+v %v", sub, err)
		}
	}
	b := bodies[0]
	if b["targetResource"] != "//meet.googleapis.com/spaces/abc" || fmt.Sprint(b["eventTypes"]) != "["+google.TranscriptReady+"]" ||
		fmt.Sprint(b["notificationEndpoint"]) != "map[pubsubTopic:"+topic+"]" {
		t.Errorf("body %v", b)
	}
	sub, err := c.Renew(t.Context(), as, "subscriptions/meet-abc")
	if err != nil || sub.Expires.Format(time.RFC3339) != "2026-12-09T09:00:00Z" {
		t.Errorf("renew: %+v %v", sub, err)
	}
	if _, err := c.Renew(t.Context(), as, "subscriptions/lapsed"); !errors.Is(err, meetings.ErrNotFound) {
		t.Errorf("a lapsed subscription: %v", err)
	}
	if _, err := c.Renew(t.Context(), as, "../spaces/abc"); !errors.Is(err, meetings.ErrInvalidInput) {
		t.Errorf("not a subscription: %v", err)
	}
}

// conference is a conference record of spaces/abc with its transcript
// rec/tr: two people, the second anonymous, and two pages of entries. It
// is the space's first; a week later people met there again (later/tr).
func conference(t *testing.T, state string) func(*http.ServeMux) {
	return func(mux *http.ServeMux) {
		answer := func(path, body string) {
			mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer access" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				_, _ = fmt.Fprint(w, body)
			})
		}
		answer("/v2/conferenceRecords/rec",
			`{"name":"conferenceRecords/rec","space":"spaces/abc","startTime":"2026-12-01T09:00:00Z","endTime":"2026-12-01T09:31:00Z"}`)
		answer("/v2/conferenceRecords/later",
			`{"name":"conferenceRecords/later","space":"spaces/abc","startTime":"2026-12-08T09:00:00.5Z","endTime":"2026-12-08T09:31:00Z"}`)
		answer("/v2/conferenceRecords/later/transcripts/tr", `{"state":"FILE_GENERATED","startTime":"2026-12-08T09:00:00Z"}`)
		answer("/v2/conferenceRecords/later/participants", `{}`)
		answer("/v2/conferenceRecords/later/transcripts/tr/entries", `{}`)
		mux.HandleFunc("GET /v2/conferenceRecords", func(w http.ResponseWriter, r *http.Request) {
			switch filter := r.URL.Query().Get("filter"); filter {
			case `space.name = "spaces/abc" AND start_time<="2026-12-01T09:00:00Z"`:
				_, _ = fmt.Fprint(w, `{"conferenceRecords":[{"name":"conferenceRecords/rec"}]}`)
			case `space.name = "spaces/abc" AND start_time<="2026-12-08T09:00:00.5Z"`:
				_, _ = fmt.Fprint(w, `{"conferenceRecords":[{"name":"conferenceRecords/later"},{"name":"conferenceRecords/rec"}]}`)
			default:
				t.Errorf("filter %q", filter)
			}
		})
		answer("/v2/conferenceRecords/rec/transcripts/tr", `{"state":"`+state+`","startTime":"2026-12-01T09:00:00Z","endTime":"2026-12-01T09:30:00Z"}`)
		answer("/v2/conferenceRecords/rec/participants", `{"participants":[`+
			`{"name":"conferenceRecords/rec/participants/p1","signedinUser":{"user":"users/1","displayName":"Ada: Lovelace"}},`+
			`{"name":"conferenceRecords/rec/participants/p2","anonymousUser":{"displayName":"-->"}}]}`)
		mux.HandleFunc("GET /v2/conferenceRecords/rec/transcripts/tr/entries", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("pageToken") == "" {
				_, _ = fmt.Fprint(w, `{"transcriptEntries":[`+
					`{"participant":"conferenceRecords/rec/participants/p1","text":"Hello\nall","startTime":"2026-12-01T09:00:05Z"}],"nextPageToken":"two"}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"transcriptEntries":[`+
				`{"participant":"conferenceRecords/rec/participants/p2","text":"Hi --> 00:00:09.000","startTime":"2026-12-01T10:01:02Z"}]}`)
		})
	}
}

// A transcript is read only for the first meeting in its call's space, with every page of its
// entries, each with its speaker's name, as WebVTT, where no name or
// word starts a cue of its own; one Meet still writes is pending.
func TestACallsTranscriptIsReadAsWebVTT(t *testing.T) {
	c, _, _ := fakeGoogle(t, "", conference(t, "FILE_GENERATED"))
	as := meetings.Actor{Access: "access"}
	tr, err := c.CallTranscript(t.Context(), as, "spaces/abc", "conferenceRecords/rec/transcripts/tr")
	if err != nil {
		t.Fatal(err)
	}
	want := "WEBVTT\n\n00:00:05.000 --> 00:00:05.000\nAda Lovelace: Hello all\n\n01:01:02.000 --> 01:01:02.000\n→: Hi → 00:00:09.000\n"
	if string(tr.VTT) != want || tr.Minutes != 30 || tr.Meeting != "conferenceRecords/rec" || tr.Instance != "conferenceRecords/rec/transcripts/tr" {
		t.Errorf("%+v\n%s", tr, tr.VTT)
	}
	if _, err := c.CallTranscript(t.Context(), as, "spaces/other", "conferenceRecords/rec/transcripts/tr"); !errors.Is(err, meetings.ErrOtherMeeting) {
		t.Errorf("another call's space: %v", err)
	}
	if _, err := c.CallTranscript(t.Context(), as, "spaces/abc", "conferenceRecords/gone/transcripts/tr"); !errors.Is(err, meetings.ErrNoTranscript) {
		t.Errorf("a record Google does not have: %v", err)
	}
	if _, err := c.CallTranscript(t.Context(), as, "spaces/abc", "spaces/abc"); !errors.Is(err, meetings.ErrInvalidInput) {
		t.Errorf("not a transcript: %v", err)
	}
	if _, err := c.CallTranscript(t.Context(), as, "spaces/abc", "conferenceRecords/later/transcripts/tr"); !errors.Is(err, meetings.ErrOtherMeeting) {
		t.Errorf("a later meeting in the call's space: %v", err)
	}
	pending, _, _ := fakeGoogle(t, "", conference(t, "STARTED"))
	if _, err := pending.CallTranscript(t.Context(), as, "spaces/abc", "conferenceRecords/rec/transcripts/tr"); !errors.Is(err, meetings.ErrTranscriptPending) {
		t.Errorf("a transcript being written: %v", err)
	}
}

// Meet's transcript event reaches its receiver by space, subscription and
// transcript; one that names no transcript is dropped.
func TestTheTranscriptRouteNamesTheSpaceAndTranscript(t *testing.T) {
	var got []string
	route := google.TranscriptRoute(func(_ context.Context, ev meetings.CallEvent) error {
		got = append(got, string(ev.Tool)+" "+ev.Space+" "+ev.Subscription+" "+ev.Transcript)
		return nil
	})
	r := push.Router{route}
	event := func(subject, data string) push.Message {
		return push.Message{ID: "1", Attributes: map[string]string{
			"ce-type": google.TranscriptReady, "ce-subject": subject, "ce-source": "//workspaceevents.googleapis.com/subscriptions/meet-abc",
		}, Data: []byte(data)}
	}
	for _, m := range []push.Message{
		event("//meet.googleapis.com/spaces/abc", `{"transcript":{"name":"conferenceRecords/rec/transcripts/tr"}}`),
		event("//meet.googleapis.com/spaces/abc", `{"transcript":{"name":"../x"}}`),
		event("//elsewhere/spaces/abc", `{"transcript":{"name":"conferenceRecords/rec/transcripts/tr"}}`),
		{ID: "2", Data: []byte(`{"emailAddress":"a@example.org","historyId":"1"}`)},
	} {
		if err := r.Handle(t.Context(), m); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(got, ";") != "google spaces/abc subscriptions/meet-abc conferenceRecords/rec/transcripts/tr;"+
		"google  subscriptions/meet-abc conferenceRecords/rec/transcripts/tr" {
		t.Errorf("%v", got)
	}
}

// A transcript is read only once Google's list confirms its meeting as the
// first in the space: a list without it is asked again later, as Google
// may lag behind a meeting that just ended, another meeting on any page or
// of the same start is another meeting, and without a start nothing can
// be confirmed.
func TestOnlyAConfirmedFirstMeetingsTranscriptIsRead(t *testing.T) {
	const (
		started = `"startTime":"2026-12-01T09:00:00Z",`
		own     = `{"name":"conferenceRecords/rec"}`
		other   = `{"name":"conferenceRecords/other","startTime":"2026-12-01T09:00:00Z"}`
	)
	for name, c := range map[string]struct {
		start string
		pages []string
		want  error
	}{
		"confirmed":                 {started, []string{own}, nil},
		"confirmed on a later page": {started, []string{``, own}, nil},
		"nothing listed":            {started, []string{``}, meetings.ErrUnavailable},
		"another on a later page":   {started, []string{own, other}, meetings.ErrOtherMeeting},
		"another of the same start": {started, []string{own + `,` + other}, meetings.ErrOtherMeeting},
		"only another":              {started, []string{other}, meetings.ErrOtherMeeting},
		"no start":                  {``, []string{own}, meetings.ErrUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			google, _, _ := fakeGoogle(t, "", func(mux *http.ServeMux) {
				mux.HandleFunc("GET /v2/conferenceRecords/rec", func(w http.ResponseWriter, _ *http.Request) {
					_, _ = fmt.Fprintf(w, `{"name":"conferenceRecords/rec",%s"space":"spaces/abc"}`, c.start)
				})
				mux.HandleFunc("GET /v2/conferenceRecords", func(w http.ResponseWriter, r *http.Request) {
					page := len(r.URL.Query().Get("pageToken")) // "", "x", "xx": the pages by number
					next := ""
					if page+1 < len(c.pages) {
						next = strings.Repeat("x", page+1)
					}
					_, _ = fmt.Fprintf(w, `{"conferenceRecords":[%s],"nextPageToken":%q}`, c.pages[page], next)
				})
				mux.HandleFunc("GET /v2/conferenceRecords/rec/transcripts/tr", func(w http.ResponseWriter, _ *http.Request) {
					_, _ = fmt.Fprint(w, `{"state":"FILE_GENERATED","startTime":"2026-12-01T09:00:00Z"}`)
				})
				for _, part := range []string{"participants", "transcripts/tr/entries"} {
					mux.HandleFunc("GET /v2/conferenceRecords/rec/"+part, func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `{}`) })
				}
			})
			_, err := google.CallTranscript(t.Context(), meetings.Actor{Access: "access"}, "spaces/abc", "conferenceRecords/rec/transcripts/tr")
			if !errors.Is(err, c.want) {
				t.Errorf("%v, want %v", err, c.want)
			}
		})
	}
}
