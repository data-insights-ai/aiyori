// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package googleapi is the google module's client of Google: the OAuth
// client at accounts.google.com with the scopes of the accesses a person
// grants (oauth.go), the account a sign-in is for (account.go), and their
// calendars, Drive, Docs, Sheets, Slides and Gmail in their name. Every
// request goes through requests.go on the egress client of Google it is
// given (docs/adr/0013-egress.md), Google's statuses read as the module's
// errors; other modules send theirs through it too (google.API, Send).
package googleapi

import (
	"context"
	"net/http"
)

// Google's hosts.
const (
	authURL    = "https://accounts.google.com/o/oauth2/v2/auth"
	tokenURL   = "https://oauth2.googleapis.com/token" //nolint:gosec // G101: an endpoint, no credential
	revokeURL  = "https://oauth2.googleapis.com/revoke"
	wwwBase    = "https://www.googleapis.com"
	gmailBase  = "https://gmail.googleapis.com"
	docsBase   = "https://docs.googleapis.com"
	sheetsBase = "https://sheets.googleapis.com"
	slidesBase = "https://slides.googleapis.com"
)

// Client speaks to Google.
type Client struct {
	http                                  *http.Client
	auth, token, revoke, www, gmail, docs string
	sheets, slides                        string
}

// Option changes a Client; tests point it at a fake Google.
type Option func(*Client)

// WithBase sends every request to base.
func WithBase(base string) Option {
	return func(c *Client) {
		c.auth, c.token, c.revoke = base+"/o/oauth2/v2/auth", base+"/token", base+"/revoke"
		c.www, c.gmail, c.docs, c.sheets, c.slides = base, base, base, base, base
	}
}

// New returns a client on h, the egress client's Google with Timeout and
// MaxAnswer.
func New(h *http.Client, opts ...Option) *Client {
	c := &Client{
		http: h, auth: authURL, token: tokenURL, revoke: revokeURL, www: wwwBase, gmail: gmailBase,
		docs: docsBase, sheets: sheetsBase, slides: slidesBase,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// get reads target with the person's token.
func (c *Client) get(ctx context.Context, access, target string, out any) error {
	return c.Send(ctx, access, http.MethodGet, target, nil, out)
}

// post sends body as JSON with the person's token.
func (c *Client) post(ctx context.Context, access, target string, body []byte, out any) error {
	return c.Send(ctx, access, http.MethodPost, target, body, out)
}
