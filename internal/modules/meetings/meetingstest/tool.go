// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package meetingstest

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
	"github.com/bds421/rho-kit/core/v2/secret"
	xoauth2 "golang.org/x/oauth2"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// Tool is a meeting tool in memory, a meetings.Client and a
// meetings.Provider: codes trade for Tokens at its token endpoint
// (TokenClient), an access token names its User, Transcripts answer by
// meeting and a call is created for a token it knows (Calls). An event
// verifies when its signature is the secret; its body is a FakeEvent.
type Tool struct {
	mu          sync.Mutex
	Codes       map[string]meetings.Tokens
	Users       map[string]string
	Transcripts map[string]meetings.Transcript
	// Unavailable are the refresh tokens the token endpoint answers 503
	// for, and the access tokens (or the users they are for) whose account
	// Google does not answer, as when it is down or an API is off.
	Unavailable map[string]bool
	// Fail answers every transcript request, when set; CallError a call.
	Fail      error
	CallError error
	refresh   int
	revoked   []string
	verifier  string
	calls     []FakeCall
	following
}

// FakeCall is a call the fake tool created: for whom, with which token.
type FakeCall struct {
	As   meetings.Actor
	Call meetings.Call
}

// FakeEvent is the body of a fake tool's event.
type FakeEvent struct {
	Validate string `json:"validate,omitempty"`
	Host     string `json:"host,omitempty"`
	Meeting  string `json:"meeting,omitempty"`
	Instance string `json:"instance,omitempty"`
}

// NewMeetingTool returns a tool without accounts.
func NewMeetingTool() *Tool {
	return &Tool{
		Codes: map[string]meetings.Tokens{}, Users: map[string]string{}, Unavailable: map[string]bool{},
		Transcripts: map[string]meetings.Transcript{}, following: newFollowing(),
	}
}

// toolBase is where the fake tool's OAuth endpoints are.
const toolBase = "https://meetings.example"

// Issuer is the fake tool's issuer, which it names in every answer
// (iss, RFC 9207), as Google does.
const Issuer = toolBase

// OAuth implements meetings.Client: the tool's endpoints at
// meetings.example, which TokenClient answers in memory; an answer
// must name Issuer.
func (m *Tool) OAuth(c meetings.Credentials, redirect string) oauth2.Provider {
	return oauth2.Provider{
		Issuer: Issuer, IssParameter: true, AuthURL: toolBase + "/authorize", TokenURL: toolBase + "/token", ClientID: c.ClientID,
		ClientSecret: secret.NewFromString(c.ClientSecret), AuthStyle: xoauth2.AuthStyleInHeader, RedirectURL: redirect,
	}
}

// Scopes implements meetings.Provider: "calls", and "transcripts" while
// they come in.
func (m *Tool) Scopes(transcripts bool) []string {
	if transcripts {
		return []string{"calls", "transcripts"}
	}
	return []string{"calls"}
}

// TokenClient sends rho-kit's Connector's token requests to m, in memory.
func (m *Tool) TokenClient() oauth2.ConnectorOption {
	return oauth2.WithConnectorHTTPClient(&http.Client{Transport: tokenEndpoint{m}})
}

// tokenEndpoint answers the code grant with Codes, for a client with a
// secret, and the refresh grant with a new access token
// "<refresh>-<r…>" an hour long for the user Users names for the refresh
// token.
type tokenEndpoint struct{ m *Tool }

// RoundTrip implements http.RoundTripper.
func (e tokenEndpoint) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := req.ParseForm(); err != nil {
		return nil, err
	}
	m := e.m
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, secret, _ := req.BasicAuth(); secret == "" {
		return answer(http.StatusUnauthorized, map[string]any{"error": "invalid_client"})
	}
	if req.PostForm.Get("grant_type") == "refresh_token" {
		refresh := req.PostForm.Get("refresh_token")
		if m.Unavailable[refresh] {
			return answer(http.StatusServiceUnavailable, map[string]any{"error": "temporarily_unavailable"})
		}
		user, ok := m.Users[refresh]
		if !ok {
			return answer(http.StatusBadRequest, map[string]any{"error": "invalid_grant"})
		}
		m.refresh++
		access := refresh + "-" + strings.Repeat("r", m.refresh)
		m.Users[access] = user
		return answer(http.StatusOK, map[string]any{"access_token": access, "token_type": "Bearer", "refresh_token": refresh, "expires_in": 3600})
	}
	t, ok := m.Codes[req.PostForm.Get("code")]
	if !ok {
		return answer(http.StatusBadRequest, map[string]any{"error": "invalid_grant"})
	}
	delete(m.Codes, req.PostForm.Get("code"))
	m.verifier = req.PostForm.Get("code_verifier")
	return answer(http.StatusOK, map[string]any{
		"access_token": t.Access, "token_type": "Bearer", "refresh_token": t.Refresh, "expires_in": int(time.Until(t.Expiry).Seconds()),
		"scope": t.Scope,
	})
}

func answer(status int, body map[string]any) (*http.Response, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(b)),
	}, nil
}

// Revoke implements meetings.Client.
func (m *Tool) Revoke(_ context.Context, _ meetings.Credentials, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.revoked = append(m.revoked, token)
	return nil
}

// User implements meetings.Client.
func (m *Tool) User(_ context.Context, access string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.Users[access]
	if !ok {
		return "", meetings.ErrGrantRefused
	}
	return u, nil
}

// Transcript implements meetings.Client.
func (m *Tool) Transcript(_ context.Context, access, meeting string) (meetings.Transcript, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fail != nil {
		return meetings.Transcript{}, m.Fail
	}
	if _, ok := m.Users[access]; !ok {
		return meetings.Transcript{}, meetings.ErrGrantRefused
	}
	t, ok := m.Transcripts[meeting]
	if !ok {
		return t, meetings.ErrNoTranscript
	}
	return t, nil
}

// SignatureHeader carries a fake event's signature.
const SignatureHeader = "X-Fake-Signature"

// Signed is body as the fake tool sends it, signed with secret.
func Signed(secret string, body []byte) meetings.SignedEvent {
	return meetings.SignedEvent{Header: http.Header{SignatureHeader: {secret}}, Body: body}
}

// Verify implements meetings.Client: the signature (SignatureHeader) is
// the secret itself.
func (m *Tool) Verify(secret string, e meetings.SignedEvent, _ time.Time) error {
	if http.Header(e.Header).Get(SignatureHeader) != secret {
		return egress.ErrBadSignature
	}
	return nil
}

// Event implements meetings.Client.
func (m *Tool) Event(_ string, body []byte) (meetings.ToolEvent, error) {
	var f FakeEvent
	if err := json.Unmarshal(body, &f); err != nil {
		return meetings.ToolEvent{}, err
	}
	if f.Validate != "" {
		return meetings.ToolEvent{Answer: []byte(`{"plainToken":"` + f.Validate + `"}`)}, nil
	}
	return meetings.ToolEvent{Ready: true, HostID: f.Host, Meeting: f.Meeting, Instance: f.Instance}, nil
}

// Revoked returns the tokens revoked so far.
func (m *Tool) Revoked() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.revoked...)
}

// Verifier is the PKCE verifier of the last exchange.
func (m *Tool) Verifier() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.verifier
}

// Kinds names the accounts in Assistants assistants and every other one
// a person.
type Kinds map[uuid.UUID]bool

// Kinds implements meetings.Kinds.
func (k Kinds) Kinds(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
	out := make(map[uuid.UUID]identity.Kind, len(ids))
	for _, id := range ids {
		out[id] = identity.KindPerson
		if k[id] {
			out[id] = identity.KindAssistant
		}
	}
	return out, nil
}

// Principals answers meetings.Principals: each account signs in as a member,
// but those Disabled holds, which are gone.
type Principals struct{ Disabled map[uuid.UUID]bool }

// NewPrincipals is Principals with nobody disabled.
func NewPrincipals() Principals { return Principals{Disabled: map[uuid.UUID]bool{}} }

// PrincipalOf implements meetings.Principals.
func (p Principals) PrincipalOf(_ context.Context, userID, _ uuid.UUID) (identity.Principal, error) {
	if p.Disabled[userID] {
		return identity.Principal{}, identity.ErrNotFound
	}
	return identity.Principal{UserID: userID, Role: identity.RoleMember}, nil
}

// CreateCall implements meetings.Provider: a call at meet.example for an
// access token the tool knows; any other is refused, as a revoked one.
// CallError, when set, is the answer to a known token, as a tool's policy
// refusing the call.
func (m *Tool) CreateCall(_ context.Context, as meetings.Actor, in meetings.CallRequest) (meetings.Call, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.Users[as.Access]; !ok {
		return meetings.Call{}, meetings.ErrGrantRefused
	}
	if m.CallError != nil {
		return meetings.Call{}, m.CallError
	}
	code := fmt.Sprintf("abc-defg-%03d", len(m.calls)+1)
	c := meetings.Call{URL: "https://meet.example/" + code, Code: code, Title: in.Title, Start: time.Now(), Space: "spaces/" + code}
	m.calls = append(m.calls, FakeCall{As: as, Call: c})
	return c, nil
}

// Calls returns the calls created so far.
func (m *Tool) Calls() []FakeCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.calls)
}

// Forget makes the tool refuse a person's tokens, as when they revoked
// Aiyori's access at the tool: the access and refresh token no longer work.
func (m *Tool) Forget(tokens ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range tokens {
		delete(m.Users, t)
	}
}
