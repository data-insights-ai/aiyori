// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package invitations is how people are invited: one invitation or many
// from a session, and the operator's first one (`aiyori invite`). It is a
// part of identity's core on its Kernel; accepting an invitation belongs
// to the root's registration and sign-on, whose transactions create the
// account and its session with it.
package invitations

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store is identity's store with the issuing of invitations.
// internal/identity/postgres implements it.
type Store interface {
	identity.Store
	// InsertInvite stores i; identity.ErrPendingInvite when its address
	// has a pending invitation.
	InsertInvite(ctx context.Context, i identity.Invite) error
	// RevokePendingInvites revokes the invitations of email that are
	// neither accepted nor revoked; RevokeExpiredInvites those of them that
	// expired by at.
	RevokePendingInvites(ctx context.Context, email string, at time.Time) error
	RevokeExpiredInvites(ctx context.Context, email string, at time.Time) error
	// ManagedAccount is how an identity provider manages the account;
	// identity.ErrNotFound when none does.
	ManagedAccount(ctx context.Context, userID uuid.UUID) (identity.Managed, error)
	// EmailConfirmed reports whether the person redeemed a link mailed to
	// the account's address, since an identity provider last changed it.
	EmailConfirmed(ctx context.Context, userID uuid.UUID) (bool, error)
	// GuestChannels are the channels of the guest invitation the account
	// accepted last; identity.ErrNotFound when it accepted none.
	GuestChannels(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
	// LeaseInviteMail leases the oldest invitation whose mail is due at now
	// until until, with the hash of the token its mail will carry;
	// identity.ErrNotFound when none is due. Its own statement: no
	// transaction stays open while the mail goes.
	LeaseInviteMail(ctx context.Context, now, until time.Time, tokenHash []byte) (identity.Invite, error)
	// SettleInviteMail stores a leased send's outcome while the invitation
	// still carries tokenHash; false when a resend or a newer invitation
	// voided it.
	SettleInviteMail(ctx context.Context, id uuid.UUID, tokenHash []byte, state identity.MailState, attempts int, next *time.Time) (bool, error)
	// ExpireInviteMails fails the mails still to go of the invitations
	// expired at now; FailInviteMails every mail still to go. Both return
	// the invitations.
	ExpireInviteMails(ctx context.Context, now time.Time) ([]uuid.UUID, error)
	FailInviteMails(ctx context.Context) ([]uuid.UUID, error)
	// LockInvite reads the invitation locked until the transaction ends.
	LockInvite(ctx context.Context, id uuid.UUID) (identity.Invite, error)
	// SetInviteMail queues the mail again: state and attempts, due now,
	// with the hash of a token nobody holds.
	SetInviteMail(ctx context.Context, id uuid.UUID, state identity.MailState, attempts int, tokenHash []byte) error
	// PendingInvites lists at most limit invitations that can still be
	// accepted at now, newest first.
	PendingInvites(ctx context.Context, now time.Time, limit int) ([]identity.Invite, error)
}

// Service issues invitations.
type Service struct {
	core   *identity.Service
	kernel identity.Kernel
	store  Store
	// byMember bounds a member's invitations (WithMemberLimit).
	byMember identity.Limiter
}

// Option changes how the part is built.
type Option func(*Service)

// WithMemberLimit bounds how many invitations someone who is no admin
// issues, keyed by the person (a day's worth): each may go by mail to any
// address they name. Past it an invitation is identity.ErrRateLimited.
func WithMemberLimit(perPerson identity.Limiter) Option {
	return func(s *Service) { s.byMember = perPerson }
}

// New issues invitations on core's Kernel and store, the core's store
// with the part's port.
func New(core *identity.Service, store Store, opts ...Option) *Service {
	s := &Service{core: core, kernel: core.Kernel(), store: store}
	for _, opt := range opts {
		opt(s)
	}
	return s
}
