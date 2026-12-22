// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package runtime derives what an account is as an agent (docs/explanation/agents.md, "The
// runtime"): never set by hand, only from what the account is. Of is how
// a call of it where it is no member runs, the module's own view; Party
// and Described.Agent are what the API shows.
package runtime

import (
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Runtime is how a call of an agent where it is no member runs: hosted in
// Aiyori, external through the envelope, or none, never asked there. The
// API shows every external agent as external and says with askable
// whether such a call reaches it (Described); none is a stored value of
// the log and of this module's checks only.
type Runtime string

// The runtimes.
const (
	Hosted   Runtime = "hosted"
	External Runtime = "external"
	None     Runtime = "none"
)

// Account is what the runtime is derived from. Identity marks a
// workflow's account keyless (identity.Store.Keyless, and its
// ServiceAccount does not find it); an integration's account is one an
// integration posts as (integrations.Integration.AccountID); a
// provisioning connection's names its provider (identity.User.Provisions);
// a system account is one a meeting feed posts as (module.Systems).
type Account struct {
	Kind         identity.Kind
	Integration  bool
	Keyless      bool
	Provisioning bool
	System       bool
	// Webhook: the account has a webhook; OptedIn: its owner opted in to
	// the invocation envelope.
	Webhook, OptedIn bool
}

// Nobody is the nil id: the owner of the organization's agents, and what
// an erased or expired person leaves behind in a row that stays for the
// log and its sums (ADR 0016).
var Nobody = uuid.UUID{}

// Agent is a service account as identity gives it: its account without
// what other modules know (Webhook, OptedIn), and its owner, the nil id
// for the organization's.
type Agent struct {
	Account
	Owner uuid.UUID
}

// Of is how a call of the account where it is no member runs: an
// assistant is hosted; an agent's service account (Party) with a webhook
// and its owner's opt-in is external; everything else is none, whatever
// keys it holds, since an MCP-only client has no way to be told of an
// invocation.
func Of(a Account) Runtime {
	switch {
	case a.Kind == identity.KindAssistant:
		return Hosted
	case Party(a) != identity.PartyAgent:
		return None
	case a.Webhook && a.OptedIn:
		return External
	default:
		return None
	}
}

// Party is what the account is to the API (ADR 0040): an assistant and a
// person's or the organization's service account are agents; a
// workflow's account and an integration's, which becomes its
// workflow's (ADR 0037), are workflows'; a provisioning connection's and
// a meeting feed's are system accounts.
func Party(a Account) identity.Party {
	switch {
	case a.Kind == identity.KindAssistant:
		return identity.PartyAgent
	case a.Kind != identity.KindService:
		return identity.PartyPerson
	case a.Provisioning, a.System:
		return identity.PartySystem
	case a.Keyless, a.Integration:
		return identity.PartyWorkflow
	default:
		return identity.PartyAgent
	}
}
