// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package holds

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store keeps the holds and the settings in the schema holds;
// internal/modules/holds/internal/postgres implements it. A lookup that
// finds nothing returns ErrNotFound.
type Store interface {
	// InTx runs fn with a Store whose writes and events commit together.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// LockHolds takes chat.HoldsLock exclusively until the transaction
	// ends: a change of the holds waits for chat's removals in flight and
	// keeps new ones waiting; in InTx.
	LockHolds(ctx context.Context) error
	InsertHold(ctx context.Context, h Hold) error
	// UpdateHold writes h's definition when the hold is still at version
	// read and active; false otherwise.
	UpdateHold(ctx context.Context, h Hold, read int) (bool, error)
	// ReleaseHold releases an active hold; false when it was released.
	ReleaseHold(ctx context.Context, id, by uuid.UUID, at time.Time) (bool, error)
	Hold(ctx context.Context, id uuid.UUID) (Hold, error)
	// Holds lists holds newest first, older than before (uuid.Max for
	// the newest).
	Holds(ctx context.Context, before uuid.UUID, limit int) ([]Hold, error)
	// ActiveHolds lists the holds in force.
	ActiveHolds(ctx context.Context) ([]Hold, error)
	// HoldsOfCustodian lists every hold that names the person.
	HoldsOfCustodian(ctx context.Context, person uuid.UUID) ([]Hold, error)
	// EraseCustodian empties what released holds recorded of the person;
	// ForgetActor drops the person from the holds, settings and steps
	// they changed.
	EraseCustodian(ctx context.Context, person uuid.UUID) error
	ForgetActor(ctx context.Context, person uuid.UUID) error
	Settings(ctx context.Context) (Settings, error)
	SaveSettings(ctx context.Context, s Settings) error
	// InsertStep stores a step with its reason; in InTx.
	InsertStep(ctx context.Context, st Step) error
	// Steps lists a hold's steps (zero: the settings'), newest first, at
	// most MaxSteps.
	Steps(ctx context.Context, holdID uuid.UUID) ([]Step, error)
	// Changed tells the compliance accounts that a hold changed
	// (hold.updated), with its id only; in InTx.
	Changed(ctx context.Context, holdID uuid.UUID, to []uuid.UUID) error
}

// Chats is what the module needs of chat's channels; chat's
// records.Service is one.
type Chats interface {
	ChannelsNamed(ctx context.Context, text string, limit int) ([]chat.Channel, error)
	ChannelsByID(ctx context.Context, ids []uuid.UUID) ([]chat.Channel, error)
}

// Accounts is what the module needs of identity: the accounts a hold
// names (identity's records.Service.AccountsOf) and who is told of a
// change.
type Accounts interface {
	AccountsOf(ctx context.Context, ids []uuid.UUID) ([]identity.User, error)
	ComplianceIDs(ctx context.Context) ([]uuid.UUID, error)
}

// Audit records every step.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}
