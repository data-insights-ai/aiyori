// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// What a module provides to the modules that need it, bound late on the
// core (Provides, Work, Core): the needing module is built first, so it
// cannot be asked for them.

// Agents are the hosted agents (assistants) the caller sees, by the rule
// of the module that hosts them (the assistant module's listAssistants and
// getAssistant), for the invocations module's list of every agent
// (Provides.Agents, Core.Agents). That module needs the invocations
// module, so it provides them instead of being asked for them.
type Agents interface {
	Visible(ctx context.Context) ([]HostedAgent, error)
	// VisibleOne is one of them by id; false for any assistant the caller
	// does not see and any other account.
	VisibleOne(ctx context.Context, id uuid.UUID) (HostedAgent, bool, error)
}

// HostedAgent is an assistant as Agents give it: Owner is the nil id for
// the organization's.
type HostedAgent struct {
	ID                    uuid.UUID
	DisplayName, Initials string
	Owner                 uuid.UUID
	Disabled              bool
}

// Webhooks tell the accounts' webhooks (the integrations module's
// Provides.Webhooks, Core.Webhooks), for a list of accounts in one read:
// the invocations module derives an agent's runtime from them. An account
// left out has none and is no integration's.
type Webhooks interface {
	WebhooksOf(ctx context.Context, accounts []uuid.UUID) (map[uuid.UUID]Webhook, error)
}

// Webhook is an account's webhook: the host it sends to, empty without
// one, and whether the account is an integration's.
type Webhook struct {
	Host        string
	Integration bool
}

// SkillScope is what a skill or a connector is bound to: the
// organization, a channel, a person or an assistant (the connectors
// module's connectors.Scope).
type SkillScope string

// SkillScopes decide who manages what is bound to a scope and who hears
// of a change there: the assistant module's skills answer them, for the
// connectors module (Skills).
type SkillScopes interface {
	Manages(ctx context.Context, p identity.Principal, scope SkillScope, owner uuid.UUID) error
	Audience(ctx context.Context, scope SkillScope, owner uuid.UUID) ([]string, error)
	// OwnerOf is the person who owns an assistant, nil for the
	// organization's. It checks no caller: call it only after Manages.
	OwnerOf(ctx context.Context, assistantID uuid.UUID) (*uuid.UUID, error)
}

// SkillImports store the skills an import brings, as the person in ctx.
type SkillImports interface {
	// Bounds are the most files and bytes a skill may have.
	Bounds() (files int, size int64)
	// Frontmatter is the frontmatter of a SKILL.md.
	Frontmatter(content []byte) (map[string]any, error)
	// Import stores one; the connectors module's ErrConflict when its
	// name is taken in the scope, ErrInvalidInput when it is no valid
	// skill.
	Import(ctx context.Context, in ImportedSkill) error
}

// ImportedSkill is a skill an import read and verified, for the scope of
// its connector.
type ImportedSkill struct {
	Scope       SkillScope
	OwnerID     uuid.UUID
	ConnectorID uuid.UUID
	// URI is its SKILL.md's at the server.
	URI   string
	Files []SkillFile
}

// SkillFile is a file of a skill, by its path inside the skill.
type SkillFile struct {
	Path    string
	Content []byte
}

// Skills are the assistant module's skills as the connectors module uses
// them (Provides.Skills, Work.Skills, Core.Skills).
type Skills interface {
	SkillScopes
	SkillImports
}
