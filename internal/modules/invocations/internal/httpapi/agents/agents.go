// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package agents is the agent as one thing (docs/explanation/agents.md, "One thing: the
// agent"): createAgent, getAgent with a hosted agent's settings,
// updateAgent, disableAgent, enableAgent and getAgentCapabilities for
// every runtime. It decides nothing of its own: each step is the
// operation it replaced, of the assistant module for a hosted agent
// (module.Agents) and of identity for an external one, called with that
// operation's scope, so a key and a person may do exactly what they
// could before.
package agents

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/externalagents"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/refusals"
	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/roster"
)

// Roster is the list of every agent: an agent the caller sees, and a
// service account as the list shows it.
type Roster interface {
	Get(ctx context.Context, id uuid.UUID) (roster.Agent, error)
	Managed(ctx context.Context, id uuid.UUID) (roster.Agent, error)
	External(ctx context.Context, u identity.User) (roster.Agent, error)
}

// Accounts are identity's operations on the service accounts that are
// external agents (createServiceAccount, disableMyServiceAccount, their
// keys), and its rename.
type Accounts interface {
	CreateServiceAccount(ctx context.Context, req externalagents.NewServiceAccount) (identity.User, error)
	RenameServiceAccount(ctx context.Context, id uuid.UUID, displayName string) (identity.User, error)
	DisableMyServiceAccount(ctx context.Context, id uuid.UUID) (identity.User, error)
	ServiceAccountKeys(ctx context.Context, id uuid.UUID) ([]identity.APIKey, error)
}

// Users are identity's admin operations on any account (disableUser,
// enableUser).
type Users interface {
	DisableUser(ctx context.Context, id uuid.UUID) (identity.User, error)
	EnableUser(ctx context.Context, id uuid.UUID) (identity.User, error)
}

// Grants are what an external agent reads where it is no member: in a
// conversation the caller reads, the channel's grant for it.
type Grants interface {
	ChannelGrant(ctx context.Context, channel, agent uuid.UUID) (reach string, documents, set bool, err error)
}

// Ports are what the agents need. Without Hosted no hosted agent is made
// or read; without Accounts or Users no external one.
type Ports struct {
	Roster   Roster
	Hosted   module.Agents
	Accounts Accounts
	Users    Users
	Grants   Grants
}

// Service is the agent as one thing.
type Service struct {
	p Ports
}

// New returns the service on p.
func New(p Ports) *Service { return &Service{p: p} }

// Shown is an agent as an operation answers it, as listAgents shows it.
type Shown = roster.Agent

// ErrHostedSettings refuses a hosted agent without its settings, or
// settings for an external one.
var ErrHostedSettings = fmt.Errorf("%w: hosted: a hosted agent's settings, only with runtime hosted", refusals.ErrInvalidInput)

// Create makes an agent of the runtime req asks for (createAgent).
func (s *Service) Create(ctx context.Context, req api.AgentRequest) (Shown, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Shown{}, err
	}
	if req.Runtime == api.AgentRuntimeHosted {
		if req.Hosted == nil || req.Role != nil {
			return Shown{}, ErrHostedSettings
		}
		ctx, err := as(ctx, p, identity.ScopeAssistantWrite)
		if err != nil {
			return Shown{}, err
		}
		a, err := s.p.Hosted.CreateHosted(ctx, req.DisplayName, req.Owner, *req.Hosted)
		if err != nil {
			return Shown{}, err
		}
		return hosted(p, a), nil
	}
	if req.Hosted != nil || req.Runtime != api.AgentRuntimeExternal {
		return Shown{}, ErrHostedSettings
	}
	ctx, err = as(ctx, p, identity.ScopeIdentityWrite)
	if err != nil {
		return Shown{}, err
	}
	personal := req.Owner == api.AgentOwnerMe
	account := externalagents.NewServiceAccount{DisplayName: req.DisplayName, Personal: &personal}
	if req.Role != nil {
		account.Role = identity.Role(*req.Role)
	}
	u, err := s.p.Accounts.CreateServiceAccount(ctx, account)
	if err != nil {
		return Shown{}, err
	}
	return s.external(ctx, u)
}

// Get is an agent the caller sees (getAgent), a hosted one with its
// settings as getAssistant gave them.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Shown, error) {
	return s.p.Roster.Get(ctx, id)
}

// Change renames an agent, and changes a hosted one's settings
// (updateAgent); ErrWrongRuntime for an external agent's hosted
// settings.
func (s *Service) Change(ctx context.Context, id uuid.UUID, c api.AgentChange) (Shown, error) {
	p, a, err := s.seen(ctx, id, true)
	if err != nil {
		return Shown{}, err
	}
	if a.Runtime == identity.RuntimeHosted {
		return s.changeHosted(ctx, p, id, c)
	}
	switch {
	case c.Hosted != nil:
		return Shown{}, identity.ErrWrongRuntime
	case c.DisplayName == nil:
		return a, nil
	}
	ctx, err = as(ctx, p, identity.ScopeIdentityWrite)
	if err != nil {
		return Shown{}, err
	}
	u, err := s.p.Accounts.RenameServiceAccount(ctx, id, *c.DisplayName)
	if err != nil {
		return Shown{}, err
	}
	return s.external(ctx, u)
}

// SetDisabled disables or enables an agent (disableAgent, enableAgent):
// a hosted one by its module's rule; an external one its owner disables
// as their own, an admin disables and enables as any account.
func (s *Service) SetDisabled(ctx context.Context, id uuid.UUID, disabled bool) (Shown, error) {
	p, a, err := s.seen(ctx, id, true)
	if err != nil {
		return Shown{}, err
	}
	if a.Runtime == identity.RuntimeHosted {
		ctx, err := as(ctx, p, identity.ScopeAssistantWrite)
		if err != nil {
			return Shown{}, err
		}
		settings, err := s.p.Hosted.SetHostedDisabled(ctx, id, disabled)
		if err != nil {
			return Shown{}, err
		}
		return hosted(p, settings), nil
	}
	ctx, err = as(ctx, p, identity.ScopeIdentityWrite)
	if err != nil {
		return Shown{}, err
	}
	var u identity.User
	switch {
	case disabled && a.Owner == p.UserID:
		u, err = s.p.Accounts.DisableMyServiceAccount(ctx, id)
	case disabled:
		u, err = s.p.Users.DisableUser(ctx, id)
	default:
		u, err = s.p.Users.EnableUser(ctx, id)
	}
	if err != nil {
		return Shown{}, err
	}
	return s.external(ctx, u)
}

// seen is the caller and the agent id they see, looked up for a change
// (Roster.Managed) or a read; ErrNotFound for any other.
func (s *Service) seen(ctx context.Context, id uuid.UUID, change bool) (identity.Principal, roster.Agent, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, roster.Agent{}, err
	}
	lookup := s.p.Roster.Get
	if change {
		lookup = s.p.Roster.Managed
	}
	a, err := lookup(ctx, id)
	return p, a, err
}

// external is u as the list shows it, once it changed.
func (s *Service) external(ctx context.Context, u identity.User) (Shown, error) {
	a, err := s.p.Roster.External(ctx, u)
	if err != nil {
		return Shown{}, err
	}
	return a, nil
}

// hosted is a hosted agent's settings as an operation answers them.
func hosted(p identity.Principal, a api.HostedAgent) Shown {
	h := module.HostedAgent{ID: uuid.UUID(a.Id), DisplayName: a.DisplayName, Initials: a.Initials, Disabled: a.Disabled, Settings: &a}
	if a.OwnerId != nil {
		h.Owner = uuid.UUID(*a.OwnerId)
	}
	return roster.Hosted(p, h)
}

// as is ctx with p doing the operation of scope, as the operation it
// replaced would: a key without the scope is refused, and an admin acts
// as one only with the scope's admin scope.
func as(ctx context.Context, p identity.Principal, scope string) (context.Context, error) {
	doing, err := p.Doing(scope)
	if err != nil {
		return nil, err
	}
	return identity.WithPrincipal(ctx, doing), nil
}

// changeHosted is Change of a hosted agent, its name beside its settings
// or in them, by updateAssistant's rule.
func (s *Service) changeHosted(ctx context.Context, p identity.Principal, id uuid.UUID, c api.AgentChange) (Shown, error) {
	change := api.HostedAgentChange{}
	if c.Hosted != nil {
		change = *c.Hosted
	}
	if change.DisplayName != nil && c.DisplayName != nil && *change.DisplayName != *c.DisplayName {
		return Shown{}, fmt.Errorf("%w: displayName: one name, here or in hosted", refusals.ErrInvalidInput)
	}
	if c.DisplayName != nil {
		change.DisplayName = c.DisplayName
	}
	ctx, err := as(ctx, p, identity.ScopeAssistantWrite)
	if err != nil {
		return Shown{}, err
	}
	settings, err := s.p.Hosted.ChangeHosted(ctx, id, change)
	if err != nil {
		return Shown{}, err
	}
	return hosted(p, settings), nil
}
