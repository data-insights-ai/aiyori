// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/connections"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/feeds"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/google/push"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/transcripts"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/meetingstest"
)

// endpoint is the endpoint with Zoom's app events and Google's pushes,
// on an empty store.
func endpoint() httpapi.Receivers {
	core := meetings.NewService(meetings.Ports{Store: meetingstest.NewStore()})
	t := transcripts.NewService(core, feeds.NewService(core), connections.NewService(core))
	return httpapi.Receivers{
		meetings.ToolZoom:   httpapi.AppEvents(t, meetings.ToolZoom),
		meetings.ToolGoogle: httpapi.Pushes(t, meetings.ToolGoogle, push.Verifier{}, nil),
	}
}

// event is a request to the tool's route, receiveMeetingEvent.
func event(t *testing.T, tool, body string) *http.Request {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/meeting-events/"+tool, strings.NewReader(body))
	r.SetPathValue("tool", tool)
	return r
}

// An event for a tool nobody set up does not verify, nor one of a tool
// without a receiver, so the handler never sees either.
func TestTheEndpointRefusesAnEventOfAToolNotSetUp(t *testing.T) {
	e := httpapi.Endpoint(endpoint())
	r := event(t, "zoom", `{"event":"x"}`)
	r.Header.Set("X-Zm-Signature", "v0=00")
	if err := e.Verify(r); !errors.Is(err, meetings.ErrBadToken) {
		t.Errorf("zoom: %v, want ErrBadToken", err)
	}
	if err := e.Verify(event(t, "teams", `{}`)); !errors.Is(err, meetings.ErrBadToken) {
		t.Errorf("a tool without a receiver: %v, want ErrBadToken", err)
	}
}

// A Google push without Google's token is refused before anything is
// read from the database (the empty store would answer ErrBadToken).
func TestTheEndpointChecksAPushsTokenFirst(t *testing.T) {
	e := httpapi.Endpoint(endpoint())
	if err := e.Verify(event(t, "google", `{}`)); !errors.Is(err, push.ErrUnverified) {
		t.Errorf("%v, want ErrUnverified", err)
	}
}
