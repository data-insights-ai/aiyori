// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliance

import (
	"context"
	"iter"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	idrecords "github.com/data-insights-ai/aiyori/internal/identity/records"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/inbox"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// Store keeps the policies and the deletions not yet finished;
// internal/compliance/postgres implements it.
type Store interface {
	// InTx runs fn in one transaction; Emit, only inside it, writes a
	// realtime event that commits with the change.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	Emit(ctx context.Context, e Event) error
	// Policy returns the stored policy, DefaultPolicy before the first change.
	Policy(ctx context.Context) (Policy, error)
	SavePolicy(ctx context.Context, p Policy, at time.Time) error
	// ChannelPolicies lists every channel's own policy, by channel id.
	ChannelPolicies(ctx context.Context) ([]ChannelPolicy, error)
	// ChannelPolicy returns ErrNotFound for a channel without one.
	ChannelPolicy(ctx context.Context, channelID uuid.UUID) (ChannelPolicy, error)
	// SaveChannelPolicy stores the channel's policy; MessageDays 0 removes it.
	SaveChannelPolicy(ctx context.Context, p ChannelPolicy, at time.Time) error
	// AddErasure records that an account is being deleted, asked for at at;
	// one recorded already is renewed with who asks now and when, but
	// keeps what the parts read first, and once audited stays as it is.
	// PendingErasures lists those not finished, oldest first.
	AddErasure(ctx context.Context, e Erasure, at time.Time) error
	PendingErasures(ctx context.Context) ([]Erasure, error)
	// MarkAudited notes that the audit log names the deletion, false when
	// it did already; ErrNotFound without a record. It returns who asked
	// for it, by which key and when, as the record has it now. In a
	// transaction it holds the record.
	MarkAudited(ctx context.Context, userID uuid.UUID, at time.Time) (Erasure, bool, error)
	// FinishErasure removes the record once every module is done.
	FinishErasure(ctx context.Context, userID uuid.UUID) error
	// DropErasure removes the record of a deletion that ended nothing, if
	// it is still the one asked for at requestedAt, and reports whether it
	// was.
	DropErasure(ctx context.Context, userID uuid.UUID, requestedAt time.Time) (bool, error)
}

// Accounts is identity's part; the identity service answers it.
type Accounts interface {
	CheckDeletion(ctx context.Context, userID uuid.UUID) error
	EraseAccount(ctx context.Context, userID uuid.UUID) error
	// Erased reports whether EraseAccount ended the account; ErrNotFound for
	// one that is gone.
	Erased(ctx context.Context, userID uuid.UUID) (bool, error)
	AccountData(ctx context.Context, userID uuid.UUID) (idrecords.AccountData, error)
	AdminIDs(ctx context.Context) ([]uuid.UUID, error)
	// Demo reports demo mode (DEMO_MODE), the only mode with visitors to
	// erase; ForgetDemoVisitor deletes an erased visitor's account itself.
	Demo() bool
	ForgetDemoVisitor(ctx context.Context, userID uuid.UUID) error
}

// Chats is chat's part; the chat service answers it. Channel is the
// caller's permission-checked view of a channel.
type Chats interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	ExpireMessages(ctx context.Context, e records.Expiry) (int, error)
	// ReleaseUnheld lets the purge take what holds kept of deleted
	// messages once none covers them; HeldOf counts what they keep of a
	// person.
	ReleaseUnheld(ctx context.Context) (int, error)
	// PruneChanges deletes the changes of conversations and people older
	// than chat keeps them (ADR 0032) and returns how many.
	PruneChanges(ctx context.Context) (int, error)
	HeldOf(ctx context.Context, person uuid.UUID, held chat.Held) (records.HeldCounts, error)
	MessagesBy(ctx context.Context, authorID uuid.UUID) iter.Seq2[records.AuthoredMessage, error]
	ReactionsBy(ctx context.Context, userID uuid.UUID) ([]chat.Reaction, error)
	PersonalDataOf(ctx context.Context, userID uuid.UUID) (records.PersonalData, error)
	EraseMember(ctx context.Context, userID uuid.UUID, admins []uuid.UUID) error
	// VisitorTrace is what chat's erasure of a demo visitor will remove:
	// the messages outside the visitor's channels, the channels touched,
	// and the channels the visitor created. EraseVisitor removes the
	// visitor's messages, reactions, files and channels,
	// which chat keeps of a workspace's people.
	VisitorTrace(ctx context.Context, userID uuid.UUID) (records.VisitorTrace, error)
	EraseVisitor(ctx context.Context, userID uuid.UUID) error
}

// Notifications is notify's part; the notify service answers it.
type Notifications interface {
	Prune(ctx context.Context, r inbox.Retention) (int, error)
	PruneChannel(ctx context.Context, channelID uuid.UUID, before time.Time) (int, error)
	PreferencesOf(ctx context.Context, userID uuid.UUID) (preferences.Preferences, error)
	NotificationsOf(ctx context.Context, recipientID uuid.UUID) iter.Seq2[notify.Notification, error]
	Erase(ctx context.Context, userID uuid.UUID) error
}

// their export; the audit service answers it.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
	About(ctx context.Context, accountID uuid.UUID) (iter.Seq2[audit.Event, error], error)
}

// Hold is legal hold (the holds module,
// docs/explanation/legal-holds.md): the holds in force, which
// chat keeps from retention and deletion itself, and what they keep of a
// person beside chat's messages (CustodianIn: how many active holds keep
// their custodian's record), for an erasure to name. It returns a count, so
// the module never imports compliance.
type Hold interface {
	chat.Holds
	CustodianIn(ctx context.Context, person uuid.UUID) (int, error)
}

// NoHold holds nothing, for a build without the holds module.
type NoHold struct{}

// Held implements Hold.
func (NoHold) Held(context.Context) (chat.Held, error) { return nil, nil }

// CustodianIn implements Hold.
func (NoHold) CustodianIn(context.Context, uuid.UUID) (int, error) { return 0, nil }

// Kept is what an erasure could not remove because a legal hold keeps it
// (GDPR Art. 17(3)(e)): what it is and how many.
type Kept struct {
	Item  KeptItem
	Count int
}

// KeptItem names a kind of thing a hold keeps of a person.
type KeptItem string

// The kinds of things a hold keeps.
const (
	KeptMessages  KeptItem = "messages"
	KeptFiles     KeptItem = "files"
	KeptReactions KeptItem = "reactions"
	// KeptCustodian is the name and address a hold recorded of its custodian.
	KeptCustodian KeptItem = "custodian"
)

// Erasure is a deletion of an account that has begun: the person, whether
// a demo visitor, and what each part read before the account ended
// (module.Personal.Prepare), by module.
type Erasure struct {
	UserID  uuid.UUID
	Visitor bool
	Kept    map[string][]byte
	// RequestedAt is when the deletion was asked for, to the microsecond;
	// the store sets it.
	RequestedAt time.Time
	// RequestedBy asked for it, with RequestedKey unless in a browser; zero
	// for a demo visitor's and one the release before recorded.
	RequestedBy, RequestedKey uuid.UUID
}
