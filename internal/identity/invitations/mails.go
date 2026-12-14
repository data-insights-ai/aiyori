// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invitations

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/resilience/v2/retry"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// MaxPending is the most pending invitations ListInvites returns.
const MaxPending = 500

// MailPolicy is how an invitation's mail is tried: 5 attempts, each after
// the one before failed, 1, 2, 4 and 8 minutes later at most (full
// jitter), so a mail server down for a quarter of an hour fails it. An
// error that wraps identity.ErrNoRecipient (the address refused or not
// allowed) is not tried again.
var MailPolicy = retry.Policy{
	MaxRetries: 4, BaseDelay: time.Minute, MaxDelay: 8 * time.Minute, Factor: 2, FullJitter: true,
	RetryIf: func(err error) bool { return !errors.Is(err, identity.ErrNoRecipient) },
}

// MailLease is how long a worker holds an invitation while its mail goes:
// past the mail's own timeout, so only a worker that died leaves it to
// the next.
const MailLease = 2 * time.Minute

// maxRound is the most mails one SendMails sends, so a round ends.
const maxRound = 100

// settleTimeout bounds storing a send's outcome.
const settleTimeout = 10 * time.Second

// SendMails sends the mails of the invitations that are due, each on its
// own schedule: a short statement leases one and stores the hash of a new
// token, the mail goes with no transaction open, and a second short
// transaction stores the outcome, only while the invitation still
// carries that token (a resend voids it). A failed send is due again
// after MailPolicy's backoff, until its attempts are spent or the address
// is refused; then the mail failed, which is audited. A mail still to go
// when its invitation expired fails at once. Each outcome tells the
// admins' open lists (identity.InvitesChanged). Without a mail server
// every mail still to go fails. The error joins the sends that failed,
// for the log; each is scheduled already.
func (s *Service) SendMails(ctx context.Context) error {
	mail := s.kernel.AccountMail()
	if mail == nil {
		return s.failMails(ctx, "no_mail_server", failAll)
	}
	if err := s.failMails(ctx, "expired", func(ctx context.Context, tx Store) ([]uuid.UUID, error) {
		return tx.ExpireInviteMails(ctx, s.kernel.Now())
	}); err != nil {
		return err
	}
	var failed error
	for range maxRound {
		if ctx.Err() != nil { // the job's time is up: the rest wait for the next
			return failed
		}
		sent, sendErr, err := s.sendNext(ctx, mail)
		if err != nil || !sent {
			return errors.Join(failed, err)
		}
		failed = errors.Join(failed, sendErr)
	}
	return failed
}

// sendNext sends the next mail that is due; false when none is.
func (s *Service) sendNext(ctx context.Context, mail identity.AccountMail) (sent bool, sendErr, err error) {
	token, hash, err := identity.NewToken(s.kernel.Random())
	if err != nil {
		return false, nil, err
	}
	now := s.kernel.Now()
	invite, err := s.store.LeaseInviteMail(ctx, now, now.Add(MailLease), hash)
	if errors.Is(err, identity.ErrNotFound) {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, fmt.Errorf("lease an invitation's mail: %w", err)
	}
	link := s.kernel.Settings().PublicURL.JoinPath("join")
	link.Fragment = token
	sendErr = s.mailLink(ctx, mail, invite, link.String())
	// The outcome is stored even when the job's time ran out during the
	// send, so a mail that went is not sent again after the lease.
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
	defer cancel()
	if err := s.settle(settleCtx, invite, hash, sendErr); err != nil {
		return false, nil, err
	}
	if sendErr != nil {
		sendErr = fmt.Errorf("invitation %s: %w", invite.ID, sendErr)
	}
	return true, sendErr, nil
}

// settle stores a send's outcome: sent, due again after the backoff, or
// failed and audited.
func (s *Service) settle(ctx context.Context, invite identity.Invite, hash []byte, sendErr error) error {
	state, attempts, next := identity.MailSent, invite.MailAttempts, (*time.Time)(nil)
	reason := "send_failed"
	if sendErr != nil {
		attempts++
		state = identity.MailFailed
		if delay, again := MailPolicy.AfterHTTP(attempts, 0, sendErr); again {
			state, next = identity.MailSending, new(s.kernel.Now().Add(delay))
		} else if errors.Is(sendErr, identity.ErrNoRecipient) {
			reason = "refused"
		}
	}
	settled := false
	err := identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		ok, err := tx.SettleInviteMail(ctx, invite.ID, hash, state, attempts, next)
		if err != nil || !ok {
			return err
		}
		settled = true
		return identity.EmitToAdmins(ctx, tx, identity.InvitesChanged)
	})
	if err != nil {
		return fmt.Errorf("store the invitation's mail: %w", err)
	}
	if settled && state == identity.MailFailed {
		s.recordFailed(ctx, invite.ID, reason)
	}
	return nil
}

// failMails fails the mails that fail returns, tells the admins and audits
// each with reason.
func (s *Service) failMails(ctx context.Context, reason string, fail func(context.Context, Store) ([]uuid.UUID, error)) error {
	var ids []uuid.UUID
	err := identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		var err error
		if ids, err = fail(ctx, tx); err != nil || len(ids) == 0 {
			return err
		}
		return identity.EmitToAdmins(ctx, tx, identity.InvitesChanged)
	})
	if err != nil {
		return fmt.Errorf("fail the invitations' mails: %w", err)
	}
	for _, id := range ids {
		s.recordFailed(ctx, id, reason)
	}
	return nil
}

func (s *Service) recordFailed(ctx context.Context, id uuid.UUID, reason string) {
	s.kernel.Record(ctx, identity.Principal{}, audit.AccountMailFailed, "invites/"+id.String(),
		map[string]string{"mail": "invitation", "reason": reason})
}

// mailLink mails the link: a recovery to the account that has the
// address, a new person's invitation in the language of who invited.
func (s *Service) mailLink(ctx context.Context, mail identity.AccountMail, invite identity.Invite, link string) error {
	account, err := s.store.UserByEmail(ctx, invite.Email)
	switch {
	case err == nil:
		return mail.Recovery(ctx, account.ID, link, invite.ExpiresAt)
	case !errors.Is(err, identity.ErrNotFound):
		return err
	case invite.CreatedBy == nil:
		return fmt.Errorf("%w: a mailed invitation without its issuer", identity.ErrNoRecipient)
	}
	return mail.Invitation(ctx, *invite.CreatedBy, invite.Email, link, invite.ExpiresAt)
}

// ListInvites lists the invitations that can still be accepted, newest
// first, with where each one's mail stands; only admins may. On a server
// that sends no mail (any more), the mails still to go fail first, so no
// invitation shows a mail that never goes.
func (s *Service) ListInvites(ctx context.Context) ([]identity.Invite, error) {
	if _, err := s.kernel.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	if s.kernel.AccountMail() == nil {
		if err := s.failMails(ctx, "no_mail_server", failAll); err != nil {
			return nil, err
		}
	}
	return s.store.PendingInvites(ctx, s.kernel.Now(), MaxPending)
}

// ResendMail queues the mail of a mailed invitation again, with a new
// link: the invitation is locked and gets the hash of a token nobody
// holds, so the link sent before stops working at once and a send under
// way cannot settle it. For one whose mail failed, or that the person
// cannot find. Only an admin may, from a browser session, as issuing it;
// an admin's or compliance account's only within identity.FreshSession.
// identity.ErrNotFound for an invitation that is not pending; ErrConflict
// for one whose link was handed over.
func (s *Service) ResendMail(ctx context.Context, id uuid.UUID) (identity.Invite, error) {
	p, err := s.kernel.RequireAdminSession(ctx)
	if err != nil {
		return identity.Invite{}, err
	}
	if s.kernel.AccountMail() == nil {
		return identity.Invite{}, errNoMail
	}
	var invite identity.Invite
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		invite, err = tx.LockInvite(ctx, id)
		if err != nil {
			return err
		}
		if err := s.resendable(p, invite); err != nil {
			return err
		}
		invite.MailState, invite.MailAttempts, invite.MailNextAt, invite.TokenHash = identity.MailSending, 0, nil, voidHash()
		if err := tx.SetInviteMail(ctx, invite.ID, invite.MailState, 0, invite.TokenHash); err != nil {
			return err
		}
		if err := tx.Emit(ctx, identity.Event{Type: identity.InviteMailQueued, Topic: identity.ServerTopic}); err != nil {
			return err
		}
		return identity.EmitToAdmins(ctx, tx, identity.InvitesChanged)
	})
	if err != nil {
		return identity.Invite{}, err
	}
	s.kernel.Record(ctx, p, audit.InviteMailResent, "invites/"+invite.ID.String(), map[string]string{"role": string(invite.Role)})
	return invite, nil
}

// resendable refuses a resend of an invitation that is not pending or was
// not mailed, and of an admin's or compliance account's from a session
// older than identity.FreshSession.
func (s *Service) resendable(p identity.Principal, invite identity.Invite) error {
	if !invite.UsableAt(s.kernel.Now()) {
		return identity.ErrNotFound
	}
	if !invite.Mailed {
		return fmt.Errorf("%w: the invitation's link was handed over, not mailed", identity.ErrConflict)
	}
	if invite.Role == identity.RoleAdmin || invite.Role == identity.RoleCompliance {
		return s.kernel.Fresh(p)
	}
	return nil
}

// voidHash is the hash of a token nobody holds: no link matches it.
func voidHash() []byte {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw) // crypto/rand never fails
	sum := sha256.Sum256(raw)
	return sum[:]
}

func failAll(ctx context.Context, tx Store) ([]uuid.UUID, error) { return tx.FailInviteMails(ctx) }
