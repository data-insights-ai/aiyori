// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Store keeps drafts, scheduled messages and reminders;
// internal/postgres implements it. Reads by user return
// ErrNotFound for another person's item.
type Store interface {
	// InTx runs fn with a Store whose writes commit together or not at all.
	InTx(ctx context.Context, fn func(context.Context, Store) error) error
	// Emit writes a realtime event; only inside InTx.
	Emit(ctx context.Context, e Event) error

	InsertScheduled(ctx context.Context, m Scheduled) error
	Scheduled(ctx context.Context, userID, id uuid.UUID) (Scheduled, error)
	// ScheduledForUpdate reads and locks one until the transaction ends.
	ScheduledForUpdate(ctx context.Context, userID, id uuid.UUID) (Scheduled, error)
	// UpdateScheduled stores everything but the owner, place and creation.
	UpdateScheduled(ctx context.Context, m Scheduled) error
	DeleteScheduled(ctx context.Context, id uuid.UUID) error
	// ScheduledOf lists messages as l asks, by send time, then id.
	ScheduledOf(ctx context.Context, l module.Listing) ([]Scheduled, error)
	CountScheduled(ctx context.Context, userID uuid.UUID) (int, error)
	// CountOf counts a person's scheduled messages and the failed ones
	// among them, within channels when it is not nil.
	CountOf(ctx context.Context, userID uuid.UUID, channels []uuid.UUID) (scheduled, failed int, err error)
	// ClaimScheduled claims the earliest due message no instance holds, by
	// the store's clock, for lease: it gets newID to post with unless it
	// has one from an earlier attempt, and ClaimedUntil. Rows
	// another transaction has locked are skipped, so instances claim
	// different ones. retry is true when an earlier attempt held it and did
	// not settle it. ErrNotFound when none is due.
	ClaimScheduled(ctx context.Context, lease time.Duration, newID uuid.UUID) (m Scheduled, retry bool, err error)

	InsertProposal(ctx context.Context, m Proposal) error
	// Proposal reads one that userID decides on (its owner) or proposed
	// (its account); ErrNotFound for anyone else.
	Proposal(ctx context.Context, userID, id uuid.UUID) (Proposal, error)
	// ProposalForUpdate reads as Proposal and locks it until the
	// transaction ends.
	ProposalForUpdate(ctx context.Context, userID, id uuid.UUID) (Proposal, error)
	DeleteProposal(ctx context.Context, id uuid.UUID) error
	// ClaimProposal holds ownerID's proposal id for one send for lease, by
	// the store's clock: a first claim with newID to post with and edited,
	// a retry (retry true: an earlier claim lapsed unsettled) with the id
	// and edited it had. ErrNotFound when another send holds it or it is
	// gone.
	ClaimProposal(ctx context.Context, ownerID, id uuid.UUID, lease time.Duration, newID uuid.UUID, edited bool) (m Proposal, retry bool, err error)
	// RenewProposalID gives a claimed proposal still posting as oldID the
	// id newID and edited instead.
	RenewProposalID(ctx context.Context, id, oldID, newID uuid.UUID, edited bool) error
	// ReleaseProposal clears a proposal's claim and id.
	ReleaseProposal(ctx context.Context, id uuid.UUID) error
	// LapsedProposals lists up to limit proposals whose claim ended by the
	// store's clock, the earliest first.
	LapsedProposals(ctx context.Context, limit int) ([]Proposal, error)
	// ProposalAccounts lists the accounts that have proposals waiting.
	ProposalAccounts(ctx context.Context) ([]uuid.UUID, error)
	// DropProposals deletes and returns the proposals made before before
	// and those of accounts.
	DropProposals(ctx context.Context, before time.Time, accounts []uuid.UUID) ([]Proposal, error)
	// ProposalsOf lists the proposals l.UserID owns, by creation, then id.
	ProposalsOf(ctx context.Context, l module.Listing) ([]Proposal, error)
	// CountProposals counts the account's waiting proposals.
	CountProposals(ctx context.Context, accountID uuid.UUID) (int, error)

	// AllOf reads every message of one person in full and ProposalsFor
	// the proposals that wait for them; ErasePerson deletes both, and
	// the proposals the person made as an account.
	AllOf(ctx context.Context, userID uuid.UUID) ([]Scheduled, error)
	ProposalsFor(ctx context.Context, ownerID uuid.UUID) ([]Proposal, error)
	ErasePerson(ctx context.Context, userID uuid.UUID) error
}

// Chat is what the module needs of conversations; chat's messages part is one.
// Each method acts for the caller in the context.
type Chat interface {
	// CanPost checks the post as Post would take it: its place, a reply
	// also sent to the channel, and its markdown unless that is empty.
	CanPost(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) error
	Post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error)
	// PostedBy checks no caller: whether the id is posted by userID there.
	PostedBy(ctx context.Context, userID, channelID, id uuid.UUID) (bool, error)
	// CanRead reports whether the caller may read the channel now.
	CanRead(ctx context.Context, channelID uuid.UUID) error
}

// Uploads keeps the files of a scheduled message until it is sent;
// chat's files part is one. It acts for the caller in the context.
type Uploads interface {
	// KeepUploads checks that ids are the caller's free uploads to the
	// channel and keeps them from the purge until at least until.
	KeepUploads(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID, until time.Time) error
	// ReleaseUploads gives the caller's uploads back to the purge's own
	// time.
	ReleaseUploads(ctx context.Context, ids []uuid.UUID) error
}

// Accounts rebuilds the author of a scheduled message or a proposal as they are at the
// time of sending; *identity.Service is
// one.
type Accounts interface {
	// PrincipalOf returns the account as it would authenticate now, with
	// the key keyID unless that is the zero UUID: an error wrapping
	// identity.ErrNotFound when the account is disabled, or
	// identity.ErrUnauthenticated when the key is revoked or expired.
	PrincipalOf(ctx context.Context, userID, keyID uuid.UUID) (identity.Principal, error)
	// Me returns the caller's account: whether it is a person's service
	// account, and whose.
	Me(ctx context.Context) (identity.User, error)
	// MayUseOwn refuses the caller acting through accountID, their own
	// service account, but as issuing it a key would allow: as its owner,
	// no guest, while the workspace lets them create one, for an enabled
	// account.
	MayUseOwn(ctx context.Context, accountID uuid.UUID) error
}

// Audit records what the module does for the audit log (a sent
// proposal); the audit service answers it.
type Audit interface {
	Record(ctx context.Context, e audit.Entry)
}
