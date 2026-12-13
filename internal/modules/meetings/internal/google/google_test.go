// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package google_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/egress/egresstest"
	"github.com/data-insights-ai/aiyori/internal/modules/google/googletest"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/google"
)

var app = meetings.Credentials{ClientID: "client.apps.googleusercontent.com", ClientSecret: "secret"}

// fakeGoogle answers as Google does for one person whose access token is
// "access"; link is the meetingUri spaces.create answers with, revoked
// collects the revoked tokens; more adds further routes.
func fakeGoogle(t *testing.T, link string, more ...func(*http.ServeMux)) (*google.Client, *httptest.Server, *[]string) {
	t.Helper()
	var revoked []string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("client_secret") != app.ClientSecret || r.FormValue("code_verifier") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"access_token":"access","refresh_token":"refresh","expires_in":3599,"scope":"`+google.Scope+`"}`)
	})
	mux.HandleFunc("POST /v2/spaces", func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer access":
		case "Bearer meet-off":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = fmt.Fprint(w, `{"error":{"code":403,"message":"Google Meet API has not been used in project 123 before or it is disabled.",`+
				`"errors":[{"reason":"accessNotConfigured"}],"status":"PERMISSION_DENIED"}}`)
			return
		default:
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprintf(w, `{"name":"spaces/abc","meetingUri":%q,"meetingCode":"abc-mnop-xyz","config":{"accessType":"TRUSTED"}}`, link)
	})
	mux.HandleFunc("POST /revoke", func(w http.ResponseWriter, r *http.Request) {
		revoked = append(revoked, r.FormValue("token"))
	})
	for _, add := range more {
		add(mux)
	}
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	if link == "" {
		link = srv.URL + "/meet/abc-mnop-xyz"
	}
	h := egresstest.To(srv).Google(time.Minute, 1<<20)
	return google.New(googletest.API(h), google.WithBase(srv.URL)), srv, &revoked
}

// A call is a Meet space of the token's person; a token Google refuses
// (401) is a refused grant, Google's policy (403) is not, and a link off
// Meet is no call.
func TestACallIsAMeetSpaceOfThePerson(t *testing.T) {
	c, srv, _ := fakeGoogle(t, "")
	as := meetings.Actor{UserID: uuid.NewV7(), Access: "access"}
	call, err := c.CreateCall(t.Context(), as, meetings.CallRequest{Title: "Weekly"})
	if err != nil || call.URL != srv.URL+"/meet/abc-mnop-xyz" || call.Code != "abc-mnop-xyz" || call.Title != "Weekly" ||
		call.Tool != meetings.ToolGoogle || call.Space != "spaces/abc" {
		t.Fatalf("%+v %v", call, err)
	}
	if _, err := c.CreateCall(t.Context(), meetings.Actor{Access: "revoked"}, meetings.CallRequest{}); !errors.Is(err, meetings.ErrGrantRefused) {
		t.Errorf("a revoked token: %v", err)
	}
	if _, err := c.CreateCall(t.Context(), meetings.Actor{Access: "meet-off"}, meetings.CallRequest{}); !errors.Is(err, google.ErrPolicy) ||
		!errors.Is(err, meetings.ErrUnavailable) || errors.Is(err, meetings.ErrGrantRefused) {
		t.Errorf("Meet off for the account: %v", err)
	}
	_, err = c.CreateCall(t.Context(), meetings.Actor{Access: "meet-off"}, meetings.CallRequest{})
	if !strings.Contains(fmt.Sprint(err), "accessNotConfigured: Google Meet API has not been used in project 123") {
		t.Errorf("Google's reason is lost: %v", err)
	}
	elsewhere, _, _ := fakeGoogle(t, "https://evil.example/abc")
	if _, err := elsewhere.CreateCall(t.Context(), as, meetings.CallRequest{}); !errors.Is(err, meetings.ErrUnavailable) {
		t.Errorf("a link off Meet: %v", err)
	}
}

// Calls ask for the one Meet scope, and for reading the person's
// conference records only while transcripts come in.
func TestCallsAskToReadTranscriptsOnlyWhileTheyComeIn(t *testing.T) {
	c := google.New(nil)
	if got := c.Scopes(false); !slices.Equal(got, []string{google.Scope}) {
		t.Errorf("without transcripts: %v", got)
	}
	if got := c.Scopes(true); !slices.Equal(got, []string{google.Scope, google.ReadScope}) || c.FollowScope() != google.ReadScope {
		t.Errorf("with transcripts: %v", got)
	}
}
