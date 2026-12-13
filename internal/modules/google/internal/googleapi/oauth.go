// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package googleapi

import (
	"net/url"
	"slices"
	"strings"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
	"github.com/bds421/rho-kit/core/v2/secret"
	xoauth2 "golang.org/x/oauth2"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// Credentials are the OAuth client a person signs in to Google with: the
// installation's app (the meetings module's) or their own.
type Credentials struct {
	ClientID, ClientSecret string
}

// OAuth is Google's authorization server for rho-kit's Connector, the
// client authenticating in the form, asking for the account's address,
// for scopes (what the meetings module's calls need) and for the scopes
// of what the person lets Aiyori use (access).
func (c *Client) OAuth(cr Credentials, redirect string, scopes []string, access ...google.Access) oauth2.Provider {
	// openid and email name the account in the ID token, which tells a
	// person's accounts apart.
	asked := append([]string{ScopeOpenID, ScopeEmail}, scopes...)
	for _, a := range access {
		asked = append(asked, scopesOf[a]...)
	}
	return oauth2.Provider{
		// Google names itself in every answer (iss, RFC 9207), as its
		// discovery announces; without its issuer here rho-kit refuses that
		// answer as another server's.
		Issuer: issuers[0], IssParameter: true,
		AuthURL: c.auth, TokenURL: c.token, ClientID: cr.ClientID, ClientSecret: secret.NewFromString(cr.ClientSecret),
		AuthStyle: xoauth2.AuthStyleInParams, RedirectURL: redirect, Scopes: asked,
		// Google issues a refresh token only offline, and a new one on every
		// consent, so connecting again replaces a grant that was revoked; a
		// further access is asked for besides those granted before
		// (incremental authorization), so the new grant holds them all.
		AuthParams: url.Values{"access_type": {"offline"}, "prompt": {"consent"}, "include_granted_scopes": {"true"}},
	}
}

// scopesOf are the scopes each access needs at Google.
var scopesOf = map[google.Access][]string{
	google.AccessCalendar:           {ScopeCalendarList, ScopeFreeBusy},
	google.AccessCalendarDetails:    {ScopeCalendarList, ScopeCalendarEvents},
	google.AccessDrive:              {ScopeDrive},
	google.AccessPersonalMail:       {ScopeMailRead},
	google.AccessPersonalMailDrafts: {ScopeMailCompose},
	google.AccessCalendarWrite:      {ScopeCalendarList, ScopeCalendarWrite},
	google.AccessDriveWrite:         {ScopeDriveWrite},
	google.AccessDocuments:          {ScopeDocuments, ScopeSpreadsheets, ScopePresentations},
	// A reply reads the mail it answers with personalMail; gmail.send
	// reads nothing.
	google.AccessPersonalMailSend:   {ScopeMailSend},
	google.AccessPersonalMailModify: {ScopeMailModify},
}

// Granted are the accesses whose scopes all are in the token answer's
// scope, which Google sends space-separated.
func (c *Client) Granted(scope string) []google.Access {
	have := strings.Fields(scope)
	var out []google.Access
	for _, a := range google.Accesses {
		if !slices.ContainsFunc(scopesOf[a], func(s string) bool { return !slices.Contains(have, s) }) {
			out = append(out, a)
		}
	}
	return out
}

// RevocationURL is where a grant is revoked (RFC 7009), for the
// connectors module, which keeps the people's grants.
func (c *Client) RevocationURL() string { return c.revoke }
