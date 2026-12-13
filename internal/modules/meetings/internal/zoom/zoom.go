// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package zoom is the meetings module's client of Zoom
// (meetings.Client): the OAuth provider at zoom.us, the user and
// the cloud recordings at api.zoom.us, and the verification of the Zoom
// app's events. Every request goes through the egress client it is given
// (docs/adr/0013-egress.md).
package zoom

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
	"github.com/bds421/rho-kit/core/v2/secret"
	"github.com/bds421/rho-kit/security/v2/netutil"
	xoauth2 "golang.org/x/oauth2"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// Zoom's hosts.
const (
	authBase = "https://zoom.us"
	apiBase  = "https://api.zoom.us/v2"
	// issuer is Zoom's authorization server's, which its discovery names.
	issuer = "https://zoom.us"
)

// Client speaks to Zoom.
type Client struct {
	http          *http.Client
	auth, api     string
	downloadHosts []string
}

// Option changes a Client; tests point it at a fake Zoom.
type Option func(*Client)

// WithBase sends the OAuth requests to auth and the API's to api, and
// lets transcripts download from their hosts.
func WithBase(auth, api string) Option {
	return func(c *Client) {
		c.auth, c.api = auth, api
		c.downloadHosts = []string{hostOf(auth), hostOf(api)}
	}
}

// New returns a client on h, the egress client's Meetings.
func New(h *http.Client, opts ...Option) *Client {
	c := &Client{http: h, auth: authBase, api: apiBase, downloadHosts: []string{"zoom.us"}}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// OAuth implements meetings.Client: Zoom's authorization server for
// rho-kit's Connector, the client authenticating in the Authorization
// header. The scopes are the app's, set at Zoom: reading the user and the
// cloud recordings. Zoom rotates the refresh token with each use.
// Zoom's issuer is named, so an answer naming another is refused (RFC
// 9207); only its OpenID discovery announces iss, so an answer without
// one is still taken.
func (c *Client) OAuth(cr meetings.Credentials, redirect string) oauth2.Provider {
	return oauth2.Provider{
		Issuer:  issuer,
		AuthURL: c.auth + "/oauth/authorize", TokenURL: c.auth + "/oauth/token", ClientID: cr.ClientID,
		ClientSecret: secret.NewFromString(cr.ClientSecret), AuthStyle: xoauth2.AuthStyleInHeader, RedirectURL: redirect,
	}
}

// Revoke implements meetings.Client.
func (c *Client) Revoke(ctx context.Context, cr meetings.Credentials, token string) error {
	form := url.Values{"token": {token}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.auth+"/oauth/revoke", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(cr.ClientID, cr.ClientSecret)
	return c.do(req, nil)
}

// User implements meetings.Client.
func (c *Client) User(ctx context.Context, access string) (string, error) {
	var me struct {
		ID string `json:"id"`
	}
	if err := c.get(ctx, access, c.api+"/users/me", &me); err != nil {
		return "", err
	}
	if me.ID == "" {
		return "", fmt.Errorf("%w: no user id", meetings.ErrUnavailable)
	}
	return me.ID, nil
}

func (c *Client) get(ctx context.Context, access, target string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	return c.do(req, out)
}

// do sends req and reads a 2xx answer as JSON into out (nil: ignored).
// 400 and 401 refuse the grant, 404 has no transcript, 429 and 5xx are
// worth a retry.
func (c *Client) do(req *http.Request, out any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return blocked(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := statusError(resp.StatusCode); err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return blocked(err)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%w: the answer is no JSON Zoom sends", meetings.ErrUnavailable)
	}
	return nil
}

func statusError(status int) error {
	switch {
	case status >= 200 && status < 300:
		return nil
	case status == http.StatusBadRequest, status == http.StatusUnauthorized:
		return meetings.ErrGrantRefused
	case status == http.StatusNotFound, status == http.StatusForbidden:
		return meetings.ErrNoTranscript
	}
	return fmt.Errorf("%w: status %d", meetings.ErrUnavailable, status)
}

// blocked marks a refusal of the egress guard; any other failure of a
// call is worth a retry.
func blocked(err error) error {
	if errors.Is(err, netutil.ErrEgressRefused) {
		return fmt.Errorf("%w: %w", egress.ErrBlocked, err)
	}
	return fmt.Errorf("%w: %w", meetings.ErrUnavailable, err)
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}
