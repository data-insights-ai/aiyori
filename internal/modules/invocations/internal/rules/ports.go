// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rules

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/handles"
)

// Store keeps the rules. The changes are idempotent: Workspace is the
// workspace's switch, off without a row; TurnOff keeps the first
// switcher of a conversation already off; PutPolicy replaces the row of
// its key; GiveYes keeps the first yes; Withdraw never removes a yes a
// hold keeps erased. The removals say whether there was a row.
type Store interface {
	Workspace(ctx context.Context) (bool, error)
	SetWorkspace(ctx context.Context, on bool, at time.Time) error
	SwitchedOff(ctx context.Context, channel uuid.UUID) (bool, error)
	TurnOff(ctx context.Context, s Switch) error
	TurnOn(ctx context.Context, channel uuid.UUID) (bool, error)
	PutPolicy(ctx context.Context, p Policy) error
	RemovePolicy(ctx context.Context, channel, agent uuid.UUID) (bool, error)
	PoliciesIn(ctx context.Context, channel uuid.UUID) ([]Policy, error)
	GiveYes(ctx context.Context, c Consent) error
	Withdraw(ctx context.Context, channel, agent, member uuid.UUID) (bool, error)
	ConsentsIn(ctx context.Context, channel uuid.UUID) ([]Consent, error)

	// AccessChanged writes the module's EventAccessChanged for the
	// conversation and SettingsChanged EventSettingsChanged, each in the
	// transaction of the change, and refuse to outside one.
	AccessChanged(ctx context.Context, channel uuid.UUID) error
	SettingsChanged(ctx context.Context) error
}

// Channels give a conversation the caller reads (chat's Channel): its
// kind, whether it is encrypted, and the caller's role there.
type Channels interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
}

// People tell which accounts are people (identity): only a person decides.
type People interface {
	PeopleOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Accounts tell which accounts are enabled and of which kind (identity):
// a channel's grant names an active service account or assistant.
type Accounts interface {
	ActiveOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
}

// Members say who of ids is in a conversation (chat's MembersAmong): a
// grant names no member, who would never read by it.
type Members interface {
	MembersAmong(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Lines post the system message that a channel's owner set what an agent
// that is no member reads there (chat's PostAgentGrant, docs/explanation/agents.md, "In a
// channel"): grant as grants.Grant.Name says it, empty for the default
// again.
type Lines interface {
	PostAgentGrant(ctx context.Context, channel, agent uuid.UUID, grant string) error
}

// Ports are what the rules need; an optional port is nil without it.
type Ports struct {
	Store Store
	// InTx runs fn in one transaction, on the store of that transaction.
	InTx func(ctx context.Context, fn func(context.Context, Store) error) error
	// Revoking runs fn in one transaction behind the locks of the rules e
	// revokes, on that transaction's store; end ends the handles e scopes
	// and closes their calls there (revoke.Service.Revoking).
	Revoking func(ctx context.Context, e handles.Event, fn func(ctx context.Context, tx Store, end func(context.Context) error) error) error
	// Channels give the operations the conversation the caller reads.
	Channels Channels
	People   People
	// Accounts tell which agent a channel's grant may name; without them
	// SetPolicy refuses every one.
	Accounts Accounts
	Members  Members
	// Lines record a channel's grant for an agent in its history; without
	// them a grant changes without a line.
	Lines Lines
	Now   func() time.Time
}

// Service decides and changes the rules.
type Service struct {
	p Ports
}

// New returns the rules on p.
func New(p Ports) *Service { return &Service{p: p} }
