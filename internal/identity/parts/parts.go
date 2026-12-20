// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package parts names the services of identity's parts
// (internal/identity/<part>) once, for the modules (module.IdentityParts)
// and internal/app. The public HTTP adapter gets a narrower struct of only
// the parts it serves.
package parts

import (
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/emergency"
	"github.com/data-insights-ai/aiyori/internal/identity/guests"
	"github.com/data-insights-ai/aiyori/internal/identity/hosts"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
	"github.com/data-insights-ai/aiyori/internal/identity/notices"
	"github.com/data-insights-ai/aiyori/internal/identity/oauth"
	"github.com/data-insights-ai/aiyori/internal/identity/passkeys"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
	"github.com/data-insights-ai/aiyori/internal/identity/provisioning"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
	"github.com/data-insights-ai/aiyori/internal/identity/settings"
	"github.com/data-insights-ai/aiyori/internal/identity/signon"
	"github.com/data-insights-ai/aiyori/internal/identity/visitors"
)

// Parts are the services of identity's parts.
type Parts struct {
	SignOn          *signon.Service
	Pictures        *pictures.Service
	ServiceAccounts *serviceaccounts.Service
	People          *people.Service
	Records         *records.Service
	Visitors        *visitors.Service
	Accounts        *accounts.Service
	Invitations     *invitations.Service
	Sessions        *sessions.Service
	Keys            *keys.Service
	Settings        *settings.Service
	Passkeys        *passkeys.Service
	Guests          *guests.Service
	Emergency       *emergency.Service
	// Provisioning is the accounts identity providers manage over SCIM;
	// the scim module speaks the protocol.
	Provisioning *provisioning.Service
	// Hosts is the internal hosts the egress client may reach (ADR 0013).
	Hosts *hosts.Service
	// Notices are the mails a person must get about their account, which
	// the delivery module's worker sends.
	Notices *notices.Service
	// OAuth is the authorization server of the MCP endpoint (docs/explanation/mcp-oauth.md).
	OAuth *oauth.Service
}
