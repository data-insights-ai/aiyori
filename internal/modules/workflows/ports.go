// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store keeps the workflows and their versions; internal/postgres
// implements it. A lookup that finds nothing returns ErrNotFound. Each
// change writes ev in its transaction.
type Store interface {
	// Workflows returns a channel's workflows, oldest first.
	Workflows(ctx context.Context, channelID uuid.UUID) ([]Workflow, error)
	Workflow(ctx context.Context, id uuid.UUID) (Workflow, error)
	// Insert stores w at version 1, written by w.OwnerID; ErrConflict when
	// its channel has a workflow of that name or limit workflows already,
	// counted with the insert.
	Insert(ctx context.Context, w Workflow, limit int, ev Event) error
	// Update stores w's name, state, owner and version and, when newVersion,
	// its definition as version w.Version written by by, if the workflow's
	// version, state, owner and name are still those of read, checked under
	// the row's lock; ErrConflict otherwise, or for a taken name. So a
	// change computed from a row another change replaced meanwhile (a
	// disable, an erased owner) is refused, not written over it.
	Update(ctx context.Context, w, read Workflow, newVersion bool, by uuid.UUID, ev Event) error
	// Delete removes a workflow with its versions.
	Delete(ctx context.Context, id uuid.UUID, ev Event) error
	// Versions returns up to limit versions below before, the newest first.
	Versions(ctx context.Context, id uuid.UUID, before, limit int) ([]Version, error)
	// OwnedBy returns the workflows a person owns, oldest first.
	OwnedBy(ctx context.Context, userID uuid.UUID) ([]Workflow, error)
	// VersionsBy returns the versions a person wrote, oldest first.
	VersionsBy(ctx context.Context, userID uuid.UUID) ([]WrittenVersion, error)
	// ErasePerson pauses the workflows the person owns and makes them and
	// the versions name them no more, as changed at at. Every workflow that
	// lost its owner gets its event, and it returns the ones it paused,
	// those that were enabled.
	ErasePerson(ctx context.Context, userID uuid.UUID, at time.Time) ([]Workflow, error)
}

// Chat is what the module needs of conversations; *chat.Service is one.
// It acts for the caller in the context.
type Chat interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
}

// Accounts tells what accounts are and which are enabled; the identity
// service answers it.
type Accounts interface {
	Kinds(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error)
	ActiveOf(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Audit records what people did; the audit service is one.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}

// Ports are what the service is built on.
type Ports struct {
	Store    Store
	Chat     Chat
	Accounts Accounts
	Audit    Audit
	Now      func() time.Time
}
