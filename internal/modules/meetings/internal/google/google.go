// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package google is the meetings module's provider for Google Meet
// (meetings.Provider, meetings.Follower): the scopes calls ask for at a
// person's sign-in, the space at meet.googleapis.com, the Workspace
// Events subscription to a space's transcripts (events.go) and the
// transcript read as WebVTT (transcripts.go). Every request goes through
// the google module (Requests, google.Service.Send), on its egress client
// of Google (docs/adr/0013-egress.md); its errors become the meetings
// module's.
package google

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	googlemodule "github.com/data-insights-ai/aiyori/internal/modules/google"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// Scope lets Aiyori create Meet spaces and read and change only those it
// created: the narrowest scope spaces.create takes. calendar.events would
// read and change every event of the person's calendars.
const Scope = "https://www.googleapis.com/auth/meetings.space.created"

// ReadScope lets Aiyori read the conference records of the person's
// spaces, with their participants and transcripts, and subscribe to their
// events: asked for only while the app brings transcripts. Renewing a
// subscription (subscriptions.patch) takes no narrower Meet scope.
const ReadScope = "https://www.googleapis.com/auth/meetings.space.readonly"

// Google's hosts.
const (
	apiBase    = "https://meet.googleapis.com"
	meetBase   = "https://meet.google.com/"
	eventsBase = "https://workspaceevents.googleapis.com"
)

// Client speaks to Google Meet.
type Client struct {
	google            Requests
	api, meet, events string
}

// Option changes a Client; tests point it at a fake Google.
type Option func(*Client)

// WithBase sends every request to base, whose /meet/ paths are the
// calls' links.
func WithBase(base string) Option {
	return func(c *Client) { c.api, c.meet, c.events = base, base+"/meet/", base }
}

// Requests send a request to Google with a person's token, as the google
// module sends its own (google.API), answering its errors.
type Requests interface {
	Send(ctx context.Context, access, method, target string, body []byte, out any) error
}

// New returns a client sending through r, the google module's service.
func New(r Requests, opts ...Option) *Client {
	c := &Client{google: r, api: apiBase, meet: meetBase, events: eventsBase}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Scopes implements meetings.Provider: Scope, and ReadScope while the
// calls' transcripts come in.
func (c *Client) Scopes(transcripts bool) []string {
	if transcripts {
		return []string{Scope, ReadScope}
	}
	return []string{Scope}
}

// space is what spaces.create answers that a call needs.
type space struct {
	Name        string `json:"name"`
	MeetingURI  string `json:"meetingUri"`
	MeetingCode string `json:"meetingCode"`
}

// CreateCall implements meetings.Provider: a Meet space of the person
// whose token as holds, with the organization's default settings. A
// space has no title or times; the call is open from now.
func (c *Client) CreateCall(ctx context.Context, as meetings.Actor, in meetings.CallRequest) (meetings.Call, error) {
	var s space
	if err := c.send(ctx, as.Access, http.MethodPost, c.api+"/v2/spaces", []byte("{}"), &s); err != nil {
		return meetings.Call{}, err
	}
	if !strings.HasPrefix(s.MeetingURI, c.meet) || s.MeetingCode == "" {
		return meetings.Call{}, fmt.Errorf("%w: the space has no Meet link", meetings.ErrUnavailable)
	}
	return meetings.Call{Tool: meetings.ToolGoogle, URL: s.MeetingURI, Code: s.MeetingCode, Title: in.Title, Start: time.Now(), Space: s.Name}, nil
}

// ErrPolicy: Google refused the call although the grant holds
// (google.ErrPolicy).
var ErrPolicy = googlemodule.ErrPolicy

// errExists: the resource exists already (409, ALREADY_EXISTS).
var errExists = googlemodule.ErrExists

// ErrGone: Google has no such resource (404), such as a subscription
// that lapsed (google.ErrGone).
var ErrGone = googlemodule.ErrGone

// asMeetings are the google module's errors as the meetings module's.
var asMeetings = []struct{ google, meetings error }{
	{googlemodule.ErrGrantRefused, meetings.ErrGrantRefused}, {googlemodule.ErrUnavailable, meetings.ErrUnavailable},
	{googlemodule.ErrNotFound, meetings.ErrNotFound}, {googlemodule.ErrConflict, meetings.ErrConflict},
	{googlemodule.ErrInvalidInput, meetings.ErrInvalidInput},
}

// send sends a JSON request with the person's token and reads the answer
// into out; an error of the google module is the meetings module's too,
// keeping its cause (ErrPolicy, ErrGone).
func (c *Client) send(ctx context.Context, access, method, target string, body []byte, out any) error {
	err := c.google.Send(ctx, access, method, target, body, out)
	for _, e := range asMeetings {
		if errors.Is(err, e.google) {
			return fmt.Errorf("%w: %w", e.meetings, err)
		}
	}
	return err
}

var _ meetings.Provider = (*Client)(nil)
