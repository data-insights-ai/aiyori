// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invitations

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// MaxPending is the most pending invitations ListInvites returns.
const MaxPending = 500

// SendMails sends the mails of the invitations that are sending, in one
// transaction that holds them, so two workers that hear the same event
// never send one twice. Each mail gets a new token, stored with the send:
// no token waits anywhere for the mail server, and one that did not go
// is void. A send that failed is counted and tried again with the job
// (the error) until it took maxAttempts; then the invitation's mail
// failed, which its admins see and is audited. Each outcome tells the
// admins' open lists (identity.InvitesChanged). A crash after a send and
// before the commit sends a new link again.
func (s *Service) SendMails(ctx context.Context, maxAttempts int) error {
	mail := s.kernel.AccountMail()
	if mail == nil {
		return nil
	}
	var failed error
	var gaveUp []identity.Invite
	err := identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		failed, gaveUp = nil, nil
		pending, err := tx.ClaimInviteMails(ctx)
		if err != nil || len(pending) == 0 {
			return err
		}
		for _, invite := range pending {
			sendErr, err := s.sendMail(ctx, tx, mail, invite, maxAttempts)
			if err != nil {
				return err
			}
			if sendErr != nil && invite.MailAttempts+1 < maxAttempts {
				failed = errors.Join(failed, fmt.Errorf("invitation %s: %w", invite.ID, sendErr))
			} else if sendErr != nil {
				gaveUp = append(gaveUp, invite)
			}
		}
		return identity.EmitToAdmins(ctx, tx, identity.InvitesChanged)
	})
	if err != nil {
		return err
	}
	for _, invite := range gaveUp {
		s.kernel.Record(ctx, identity.Principal{}, audit.AccountMailFailed, "invites/"+invite.ID.String(),
			map[string]string{"mail": "invitation", "reason": "send_failed"})
	}
	return failed
}

// sendMail mails one invitation's link with a new token and settles its
// state; sendErr is the mail server's answer, err the store's.
func (s *Service) sendMail(ctx context.Context, tx Store, mail identity.AccountMail, invite identity.Invite, maxAttempts int) (sendErr, err error) {
	token, hash, err := identity.NewToken(s.kernel.Random())
	if err != nil {
		return nil, err
	}
	link := s.kernel.Settings().PublicURL.JoinPath("join")
	link.Fragment = token
	sendErr = s.mailLink(ctx, tx, mail, invite, link.String())
	state, attempts := identity.MailSent, invite.MailAttempts
	if sendErr != nil {
		attempts++
		state = identity.MailSending
		if attempts >= maxAttempts {
			state = identity.MailFailed
		}
	}
	if err := tx.SetInviteMail(ctx, invite.ID, state, attempts, hash); err != nil {
		return nil, fmt.Errorf("store the invitation's mail: %w", err)
	}
	return sendErr, nil
}

// mailLink mails the link: a recovery to the account that has the
// address, a new person's invitation in the language of who invited.
func (s *Service) mailLink(ctx context.Context, tx Store, mail identity.AccountMail, invite identity.Invite, link string) error {
	account, err := tx.UserByEmail(ctx, invite.Email)
	switch {
	case err == nil:
		return mail.Recovery(ctx, account.ID, link, invite.ExpiresAt)
	case !errors.Is(err, identity.ErrNotFound):
		return err
	case invite.CreatedBy == nil:
		return errors.New("invitations: a mailed invitation without its issuer")
	}
	return mail.Invitation(ctx, *invite.CreatedBy, invite.Email, link, invite.ExpiresAt)
}

// ListInvites lists the invitations that can still be accepted, newest
// first, with where each one's mail stands; only admins may.
func (s *Service) ListInvites(ctx context.Context) ([]identity.Invite, error) {
	if _, err := s.kernel.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	return s.store.PendingInvites(ctx, s.kernel.Now(), MaxPending)
}

// ResendMail queues the mail of a mailed invitation again, with a new
// link that voids the one before: for one whose mail failed, or that the
// person cannot find. Only an admin may, from a browser session, as
// issuing it; an admin's or compliance account's only within
// identity.FreshSession. identity.ErrNotFound for an invitation that is
// not pending; ErrConflict for one whose link was handed over.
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
		invite, err = tx.InviteByID(ctx, id)
		if err != nil {
			return err
		}
		if !invite.UsableAt(s.kernel.Now()) {
			return identity.ErrNotFound
		}
		if !invite.Mailed {
			return fmt.Errorf("%w: the invitation's link was handed over, not mailed", identity.ErrConflict)
		}
		if invite.Role == identity.RoleAdmin || invite.Role == identity.RoleCompliance {
			if err := s.kernel.Fresh(p); err != nil {
				return err
			}
		}
		invite.MailState, invite.MailAttempts = identity.MailSending, 0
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
