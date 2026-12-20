// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identityparts "github.com/data-insights-ai/aiyori/internal/identity/parts"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
	"github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
	"github.com/data-insights-ai/aiyori/internal/identity/visitors"
)

// IdentityParts are the services of identity's parts, which a module calls
// as it calls identity.
type IdentityParts = identityparts.Parts

// Accounts is identity with the parts modules ask (its accounts that are
// not people, people, records and visitors), for a module's port that asks more than one.
type Accounts struct {
	*identityCore
	*serviceAccounts
	*peopleService
	*recordsService
	*visitorsService
}

// identityCore and the parts' aliases name the embedded
// services, whose types share the name Service.
type (
	identityCore    = identity.Service
	serviceAccounts = serviceaccounts.Service
	peopleService   = people.Service
	recordsService  = records.Service
	visitorsService = visitors.Service
)

// Core is identity's core of a.
func (a Accounts) Core() *identity.Service { return a.identityCore }

// NewAccounts joins core and its parts.
func NewAccounts(core *identity.Service, parts IdentityParts) Accounts {
	return Accounts{core, parts.ServiceAccounts, parts.People, parts.Records, parts.Visitors}
}

// Accounts fills a port that asks identity and its parts.
func (c Core) Accounts() Accounts { return NewAccounts(c.Identity, c.IdentityParts) }

// SignIns is the session cookie and user agent of identity's HTTP
// adapter, which a module's adapter may not import.
type SignIns interface {
	// UserAgent is the request's user agent, which a new session records.
	UserAgent(ctx context.Context) string
	// SignedIn answers a sign-in with the account and its session cookie.
	SignedIn(s identity.SignedIn) api.SignedInJSONResponse
}
