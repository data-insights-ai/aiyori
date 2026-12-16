// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"time"
	"uuid"
)

// Store keeps the module's schema. InTx runs fn in one transaction.
type Store interface {
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// LockHolds takes chat.HoldsLock shared until the transaction ends,
	// so a hold committed before is seen and one after waits.
	LockHolds(ctx context.Context) error

	OpenInvocation(ctx context.Context, i Invocation) error
	SetPolicy(ctx context.Context, p Policy) error
	SayYes(ctx context.Context, c Consent) error
	SwitchOff(ctx context.Context, s Switch) error
	ShowNotice(ctx context.Context, n Notice) error
	OptIn(ctx context.Context, e Envelope) error

	// AskedBy lists the person's invocations, oldest first.
	AskedBy(ctx context.Context, person uuid.UUID) ([]Invocation, error)
	// InvocationsOf lists the agents' invocations, oldest first.
	InvocationsOf(ctx context.Context, agents []uuid.UUID) ([]Invocation, error)
	ConsentsOf(ctx context.Context, person uuid.UUID) ([]Consent, error)
	PoliciesSetBy(ctx context.Context, person uuid.UUID) ([]Policy, error)
	SwitchesOffBy(ctx context.Context, person uuid.UUID) ([]Switch, error)
	NoticesOf(ctx context.Context, person uuid.UUID) ([]Notice, error)
	EnvelopesOptedInBy(ctx context.Context, person uuid.UUID) ([]Envelope, error)

	// ForgetAsker, ForgetPolicySetter and ForgetSwitcher put Nobody in
	// place of the person outside the held conversations.
	ForgetAsker(ctx context.Context, person uuid.UUID, held []uuid.UUID) error
	ForgetPolicySetter(ctx context.Context, person uuid.UUID, held []uuid.UUID) error
	ForgetSwitcher(ctx context.Context, person uuid.UUID, held []uuid.UUID) error
	// EraseConsents deletes the person's yeses outside the held
	// conversations and marks those inside erased at at.
	EraseConsents(ctx context.Context, person uuid.UUID, held []uuid.UUID, at time.Time) error
	// ForgetOptIns puts Nobody in place of the person who opted in; the
	// opt-in stays the agent's.
	ForgetOptIns(ctx context.Context, person uuid.UUID) error
	DeleteNotices(ctx context.Context, person uuid.UUID) error
	// ForgetAskersBefore puts Nobody in place of the askers of at most
	// limit invocations created before before, outside the held
	// conversations, and says how many.
	ForgetAskersBefore(ctx context.Context, before time.Time, held []uuid.UUID, limit int) (int, error)
}

// Holds names the conversations legal holds keep (chat's
// records.Service.HeldScope): what the module keeps by conversation
// stays there for the hold. The caller holds Store.LockHolds.
type Holds interface {
	HeldConversations(ctx context.Context) ([]uuid.UUID, error)
}

// Owners names the agents a person owns (identity's assistants and
// personal service accounts), whose invocations their export holds.
type Owners interface {
	AgentsOwnedBy(ctx context.Context, person uuid.UUID) ([]uuid.UUID, error)
}

// Ports are what the service needs.
type Ports struct {
	Store  Store
	Holds  Holds
	Owners Owners
	// Now is the clock; nil reads time.Now.
	Now func() time.Time
}
