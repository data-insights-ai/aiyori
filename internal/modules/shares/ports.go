// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store keeps the shares, their deliveries and the receipts of what the
// other side sent; internal/postgres implements it.
type Store interface {
	// InTx runs fn with a Store whose writes commit together or not at all.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// Emit writes share.changed on the channel; only inside InTx.
	Emit(ctx context.Context, channelID uuid.UUID) error

	InsertShare(ctx context.Context, sh Share) error
	ShareByID(ctx context.Context, id uuid.UUID) (Share, error)
	// ShareOfChannel is the channel's share; ErrNotFound when it has none.
	ShareOfChannel(ctx context.Context, channelID uuid.UUID) (Share, error)
	// Shares lists every share, by id.
	Shares(ctx context.Context) ([]Share, error)
	// ActivateShare stores an invited share as connected, with its
	// account and the other side, and spends its code; ErrNotFound when
	// it no longer waits.
	ActivateShare(ctx context.Context, sh Share) error
	DeleteShare(ctx context.Context, id uuid.UUID) error
	// QueueShareDelivery stores d as pending, or makes the pending one of
	// the same share, kind and subject due at d's time, which ends its
	// lease.
	QueueShareDelivery(ctx context.Context, d ShareDelivery) error
	// ClaimShareDelivery takes the oldest due delivery, counts an attempt
	// and leases it until leaseUntil, dropping a WaitingForUpdate error so
	// RaisePeerProtocolVersion does not wake it in flight; false when none
	// is due.
	ClaimShareDelivery(ctx context.Context, now, leaseUntil time.Time) (ShareDelivery, bool, error)
	// FinishShareDelivery stores an outcome and its attempts under the
	// lease it was claimed with; else batchworker.ErrLeaseLost. A delivery
	// that is gone is no error.
	FinishShareDelivery(ctx context.Context, d ShareDelivery, lease time.Time) error
	// ShareDeliveryCounts counts the share's deliveries that failed, and
	// those pending with the error WaitingForUpdate.
	ShareDeliveryCounts(ctx context.Context, shareID uuid.UUID) (failed, waiting int, err error)
	// RaisePeerProtocolVersion stores version as the other side's when it
	// is higher than the one stored (none is 1), and then makes the
	// share's deliveries that wait for an update (WaitingForUpdate, none
	// under a lease) due at now.
	RaisePeerProtocolVersion(ctx context.Context, shareID uuid.UUID, version int, now time.Time) error
	// ShareMessageSent reports whether the delivery log has the message as
	// sent to the other side.
	ShareMessageSent(ctx context.Context, shareID, messageID uuid.UUID) (bool, error)
	// DeleteShareDeliveriesBefore removes finished deliveries created
	// before t, except those of messages the other side took although they
	// are older than the share (by the time in their id): only they tell
	// that a later deletion has to reach it.
	DeleteShareDeliveriesBefore(ctx context.Context, t time.Time) (int64, error)
	// ReceiveShareEvent records an event id the other side sent and
	// reports whether it is new; DeleteShareReceiptsBefore forgets the
	// ids received before t.
	ReceiveShareEvent(ctx context.Context, shareID, eventID uuid.UUID, at time.Time) (bool, error)
	DeleteShareReceiptsBefore(ctx context.Context, t time.Time) (int64, error)
}

// Chat is what shares do in their channels; chat.Service answers it.
// Every call acts for the principal in ctx: the caller, or a share's
// account (asAccount).
type Chat interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	AddMember(ctx context.Context, channelID, userID uuid.UUID) (chat.Member, error)
	// DropMember removes a share's account without a caller, when the
	// other side ended the share.
	DropMember(ctx context.Context, channelID, userID uuid.UUID) error
	Post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error)
	// Message gives a message's metadata; its text comes from BodyReader.
	Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error)
	// The copy of a relayed message, its edit (newer than the copy) and
	// deletion as the share's account, whether retention took it, its
	// removed authors, and letting the other side's account in when it
	// connects (no caller).
	MessageByOrigin(ctx context.Context, channelID, originID uuid.UUID) (chat.MessageView, error)
	EditRelayed(ctx context.Context, messageID uuid.UUID, markdown string, changedAt time.Time, noPreviews bool) error
	OriginExpired(ctx context.Context, channelID, originID uuid.UUID) (bool, error)
	ForgetExpiredOrigins(ctx context.Context, channelID uuid.UUID) error
	Delete(ctx context.Context, messageID uuid.UUID) error
	ForgetOriginAuthor(ctx context.Context, channelID, originAuthorID uuid.UUID) error
	AdmitMember(ctx context.Context, channelID, userID uuid.UUID) error
}

// BodyReader gives the text a share sends; chat.Service.Bodies answers it
// and refuses end-to-end encrypted channels
// (docs/adr/0006-end-to-end-encryption.md).
type BodyReader interface {
	Bodies(ctx context.Context, channelID uuid.UUID, messageIDs []uuid.UUID) (map[uuid.UUID]string, error)
}

// Accounts creates the service account a share's other side posts as and
// disables it when the share ends; the identity service answers it.
type Accounts interface {
	CreateIntegrationAccount(ctx context.Context, displayName string) (identity.User, error)
	DisableIntegrationAccount(ctx context.Context, accountID uuid.UUID) error
}

// People names the authors and mentions the other side reads; the
// identity service answers it.
type People interface {
	DirectoryEntries(ctx context.Context, ids []uuid.UUID) ([]identity.Person, error)
}

// Authors reads whether a person lets the links they post get previews
// (identity's people.Service.LinkPreviewsOf), so a relayed copy on the
// other side gets none either.
type Authors interface {
	LinkPreviewsOf(ctx context.Context, userID uuid.UUID) (bool, error)
}

// GroupNames names the groups a message mentions; chat answers it through
// the groups module (chat.Service.GroupNames).
type GroupNames interface {
	GroupNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
}

// Workspace gives the workspace's name, which the other side names its
// account after; the identity service answers it.
type Workspace interface {
	Workspace(ctx context.Context) (identity.Workspace, error)
}

// Sender sends requests outside under the egress rules (ADR 0013); an
// address the rules refuse fails with an error wrapping egress.ErrBlocked.
type Sender interface {
	Send(ctx context.Context, r egress.Request) (egress.Response, error)
}

// Limiter bounds how often a key may act; rho-kit's keyed rate limiter
// satisfies it.
type Limiter interface {
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}

type unlimited struct{}

func (unlimited) Allow(context.Context, string) (bool, time.Duration, error) { return true, 0, nil }

// Sealer seals secrets at rest bound to what they belong to: rho-kit's
// envelope Box over SECRETS_KEK.
type Sealer interface {
	Seal(ctx context.Context, plain []byte, binding ...string) ([]byte, error)
	Open(ctx context.Context, sealed []byte, binding ...string) ([]byte, error)
}

// Audit records the changes of shares; the audit log satisfies it.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}
