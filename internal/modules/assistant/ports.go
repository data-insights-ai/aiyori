// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

// Store keeps the assistants' settings; internal/modules/assistant/internal/postgres
// implements it. A lookup that finds nothing returns ErrNotFound.
type Store interface {
	InsertSettings(ctx context.Context, s Settings) error
	// DeleteSettings removes the settings of an assistant whose account
	// could not be created.
	DeleteSettings(ctx context.Context, assistantID uuid.UUID) error
	Settings(ctx context.Context, assistantID uuid.UUID) (Settings, error)
	// AllSettings returns every assistant's settings by id.
	AllSettings(ctx context.Context) (map[uuid.UUID]Settings, error)
	// UpdateSettings replaces provider, model, instructions, the browser,
	// workspace and web switches and the time of change and counts the
	// version up, if the stored version is still s.Version; ErrConflict
	// otherwise. The connector limit stays (SetConnectorLimit).
	UpdateSettings(ctx context.Context, s Settings) error
	// SetDefault makes the assistant the default of its owner (nil for the
	// organization), replacing the one before, or clears it; it does not
	// change Settings.Version.
	SetDefault(ctx context.Context, assistantID uuid.UUID, owner *uuid.UUID, isDefault bool) error
	// SetConnectorLimit replaces the connectors the assistant may use,
	// with AssistantsChanged in the same transaction; it does not change
	// Settings.Version.
	SetConnectorLimit(ctx context.Context, assistantID uuid.UUID, l ConnectorLimit) error
	// OrganizationInstructions returns the instructions every assistant
	// follows; empty for none.
	OrganizationInstructions(ctx context.Context) (string, error)
	// SetOrganizationInstructions replaces them, with
	// InstructionsChanged in the same transaction.
	SetOrganizationInstructions(ctx context.Context, text string, by uuid.UUID, at time.Time) error
}

// Accounts holds the assistants' accounts; the identity service answers
// it (wired in internal/app). Its methods check no caller; this module
// does.
type Accounts interface {
	CreateAssistantAccount(ctx context.Context, a serviceaccounts.NewAssistantAccount) (identity.User, error)
	AssistantAccount(ctx context.Context, id uuid.UUID) (identity.User, error)
	AssistantAccounts(ctx context.Context) ([]identity.User, error)
	UpdateAssistantAccount(ctx context.Context, id uuid.UUID, p serviceaccounts.AssistantProfile) (identity.User, error)
	SetAssistantDisabled(ctx context.Context, id uuid.UUID, disabled bool) (identity.User, error)
	// Kinds tells whether the caller is a person, who may own an assistant.
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
	// AdminIDs lists the workspace's enabled admins, told when an
	// observer pauses for billing.
	AdminIDs(ctx context.Context) ([]uuid.UUID, error)
}

// Models is the configured provider's catalog; internal/modules/assistant/internal/clients/llm
// answers it from rho-llm's registry.
type Models interface {
	Catalog() Catalog
}

// Audit records configuration changes; the audit service answers it
// (wired in internal/app).
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Menus tells every browser that the slash commands changed: who answers
// a person's commands follows the assistants and their defaults. The
// wire writes module.SlashCommandsChanged through the outbox.
type Menus interface {
	CommandsChanged(ctx context.Context) error
}

// Keys tells which providers a key is in place for; billing's Service
// answers it.
type Keys interface {
	// KeyedProviders are the providers some key is in place for that the
	// policy lets pay for the caller's assistants.
	KeyedProviders(ctx context.Context) (map[string]bool, error)
}
