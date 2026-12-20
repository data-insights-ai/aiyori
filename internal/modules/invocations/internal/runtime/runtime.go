// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package runtime derives where an agent's work runs (docs/explanation/agents.md, "The
// runtime"): never set by hand, only from what the account is.
package runtime

import (
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Runtime is how an agent answers.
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
// provisioning connection's names its provider (identity.User.Provisions).
type Account struct {
	Kind         identity.Kind
	Integration  bool
	Keyless      bool
	Provisioning bool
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

// Of is the account's runtime: an assistant is hosted; a service account
// of a person or the organization with a webhook and its owner's opt-in
// is external, unless it is an integration's, a workflow's or a
// provisioning connection's; everything else is none, whatever keys it
// holds, since an MCP-only client has no way to be told of an invocation.
func Of(a Account) Runtime {
	switch {
	case a.Kind == identity.KindAssistant:
		return Hosted
	case a.Kind != identity.KindService, a.Integration, a.Keyless, a.Provisioning:
		return None
	case a.Webhook && a.OptedIn:
		return External
	default:
		return None
	}
}
