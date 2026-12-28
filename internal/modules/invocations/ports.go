// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"io"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/admission"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/envelopes"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/limits"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/notices"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/optins"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/personaldata"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/revoke"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/rules"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/runtime"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/stepcalls"
)

// Store keeps the module's whole schema, which one adapter implements
// (internal/postgres). It is wide by design: it is only the sum of the
// parts' ports, each of which the part defines as narrow as it uses it,
// and the service hands each part only its own. InTx runs fn in one
// transaction.
type Store interface {
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	calllog.Store
	handles.Store
	stepcalls.Store
	revoke.Store
	rules.Store
	optins.Store
	notices.Store
	admission.Store
	envelopes.Store
	personaldata.Store
	limits.UseStore
}

// Holds reads what legal holds keep by conversation and person (chat's
// records.Service.HeldScope); the caller holds Store.LockHolds in the
// transaction it reads them in.
type Holds = personaldata.Holds

// Owners names the agents a person owns (identity's assistants and
// personal service accounts), whose invocations their export holds.
type Owners interface {
	AgentsOwnedBy(ctx context.Context, person uuid.UUID) ([]uuid.UUID, error)
}

// Members says who of ids is in a conversation (chat's MembersAmong): an
// owner reads their agent's invocations only where they are a member,
// and a channel's grant names no member.
type Members interface {
	MembersAmong(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Accounts tell which accounts are enabled and of which kind (identity):
// a channel's grant names an active service account or assistant, and a
// command's asker that is no person asks at an agent's depth.
type Accounts interface {
	ActiveOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
}

// People tells which accounts are people and which guests (identity).
type People interface {
	PeopleOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	Guests(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Agents tell what the runtimes of service accounts are derived from
// and who owns them (identity), for a list of users in one read: an id
// that is no service account, or a keyless one, is left out, and its
// zero Agent is none.
type Agents interface {
	AgentsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Agent, error)
}

// Webhooks tell the accounts' webhooks (integrations, through
// module.Core.Webhooks), for a list of users in one read; an account
// left out has none and is no integration's. Without them every service
// account is none.
type Webhooks = module.Webhooks

// Webhook is an account's webhook: the host it sends to, empty without
// one, and whether the account is an integration's.
type Webhook = module.Webhook

// Channels give a conversation the caller reads (chat's Channel).
type Channels = rules.Channels

// Lines post the system line of a channel's grant for an agent (chat's
// PostAgentGrant).
type Lines = rules.Lines

// Ports are what the service needs.
type Ports struct {
	Store   Store
	Holds   Holds
	Owners  Owners
	Members Members
	People  People
	Agents  Agents
	// Accounts tell which agent a channel's grant may name; without them
	// SetPolicy refuses every one.
	Accounts Accounts
	// Channels give the operations the conversation the caller reads.
	Channels Channels
	// Lines record a channel's grant for an agent in its history; without
	// them a grant changes without a line.
	Lines Lines
	// Webhooks derive the service accounts' runtimes; the api's core binds
	// them late, to integrations' (module.Core.Webhooks).
	Webhooks Webhooks
	// Systems tell the accounts a module runs for a connection (the
	// meetings module's feeds, module.Core.Systems), which are no agents;
	// the api's core binds them late, nil elsewhere.
	Systems runtime.Systems
	// Erasures tell the retention sweep which accounts are erased
	// (identity's records); without them ForgetErased refuses.
	Erasures identity.Erasures
	// Demo: identity deletes erased demo visitors for good, so the sweep
	// also looks for the ids it no longer knows (identity.ErasedSweep).
	Demo bool
	// ErasedPage is how many erased accounts ForgetErased forgets in one
	// transaction; 0 is identity.ErasedPage.
	ErasedPage int
	// Caps count invocations against the caps; nil limiters cap nothing.
	Caps Caps
	// CapSizes are the caps' sizes the admins read (Settings).
	CapSizes CapSizes
	// Random makes read handles' tokens; nil reads crypto/rand.
	Random io.Reader
	// Now is the clock; nil reads time.Now.
	Now func() time.Time
}
