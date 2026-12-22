// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invitations

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// MaxInvites is how many invitations one request may create.
const MaxInvites = 100

// InviteRequest is one row of Invites. A guest's names the channels it
// joins and when its access ends (Guest).
type InviteRequest struct {
	Email string
	Role  identity.Role
	Guest GuestTerms
	// Mail sends a new person's link to Email instead of returning it,
	// when the server sends mail; redeeming it confirms the address, which
	// lets an admin recover the account later. A guest's link is returned.
	Mail bool
}

// InviteResult is the outcome of one row: the invitation, or why it
// failed.
type InviteResult struct {
	Email  string
	Issued IssuedInvite
	Err    error
}

// Invite creates an invitation for email with role, from a browser
// session: an invitation becomes a passkey and a session, which would
// outlive a leaked key (ADR 0009). Admins may; members too when the
// workspace lets everyone invite, and then only as members.
func (s *Service) Invite(ctx context.Context, email string, role identity.Role) (IssuedInvite, error) {
	caller, adminsOnly, err := s.mayInvite(ctx)
	if err != nil {
		return IssuedInvite{}, err
	}
	return s.inviteAs(ctx, caller, adminsOnly, InviteRequest{Email: email, Role: role})
}

// Invites creates an invitation per row, each as identity.Invite would, and
// reports each row's outcome; one failing row does not stop the others.
// An address listed twice fails its second row.
func (s *Service) Invites(ctx context.Context, rows []InviteRequest) ([]InviteResult, error) {
	caller, adminsOnly, err := s.mayInvite(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || len(rows) > MaxInvites {
		return nil, fmt.Errorf("%w: items: 1 to %d invitations", identity.ErrInvalidInput, MaxInvites)
	}
	results := make([]InviteResult, len(rows))
	seen := map[string]bool{}
	for i, row := range rows {
		results[i].Email = row.Email
		key := strings.ToLower(strings.TrimSpace(row.Email))
		if seen[key] {
			results[i].Err = fmt.Errorf("%w: email: listed twice", identity.ErrInvalidInput)
			continue
		}
		seen[key] = true
		results[i].Issued, results[i].Err = s.inviteAs(ctx, caller, adminsOnly, row)
	}
	return results, nil
}

// mayInvite returns the caller when they may invite at all, and whether
// the workspace lets only admins invite.
func (s *Service) mayInvite(ctx context.Context) (identity.Principal, bool, error) {
	caller, err := s.kernel.RequireSession(ctx)
	if err != nil {
		return identity.Principal{}, false, err
	}
	w, err := s.core.Workspace(ctx)
	if err != nil {
		return identity.Principal{}, false, err
	}
	if !w.Invitations.Allows(caller) {
		return identity.Principal{}, false, identity.ErrForbidden
	}
	return caller, w.Invitations == identity.WhoAdmins, nil
}

// errNotInvitable is what a member hears for an address that has an
// account, whatever its state or role, or a pending invitation: one text,
// so a member learns nothing about other accounts.
var errNotInvitable = fmt.Errorf("%w: email: this address cannot be invited; please ask an admin", identity.ErrInvalidInput)

// issuer is who issues an invitation: an account (nil for the operator
// command) and the key it used, whether it acts as an admin, and whether the workspace lets
// only admins invite.
type issuer struct {
	by         *uuid.UUID
	key        uuid.UUID
	admin      bool
	adminsOnly bool
	// mail asks to mail a new person's link (InviteRequest.Mail).
	mail bool
	// firstAdmin issues only while the workspace has no enabled admin
	// (FirstAdmin).
	firstAdmin bool
}

// ErrHasAdmin is FirstAdmin's answer once the workspace has an enabled
// admin: nothing was issued.
var ErrHasAdmin = errors.New("the workspace has an admin")

// inviteAs issues one invitation for a caller who may invite. Only an
// admin invites to a role other than member (Role.NeedsAdminToGrant), and
// only an admin invites an address that has an account: that invitation
// adds a passkey to it (recovery), whose link goes by mail to the account's
// address and never to the admin (recoverable). An admin's or compliance
// account is granted only from a session signed in within
// identity.FreshSession, as a role change is. Anyone but an admin has a
// day's worth of invitations (WithMemberLimit), refused ones included.
func (s *Service) inviteAs(ctx context.Context, caller identity.Principal, adminsOnly bool, row InviteRequest) (IssuedInvite, error) {
	if !caller.ActsAsAdmin() && row.Role.NeedsAdminToGrant() {
		return IssuedInvite{}, identity.ErrForbidden
	}
	if row.Role == identity.RoleAdmin || row.Role == identity.RoleCompliance {
		if err := s.kernel.Fresh(caller); err != nil {
			return IssuedInvite{}, err
		}
	}
	terms, err := s.guestTerms(ctx, caller, row)
	if err != nil {
		return IssuedInvite{}, err
	}
	if !caller.ActsAsAdmin() {
		if err := identity.Allow(ctx, s.byMember, caller.UserID.String()); err != nil {
			return IssuedInvite{}, err
		}
	}
	from := issuer{by: &caller.UserID, key: caller.KeyID, admin: caller.ActsAsAdmin(), adminsOnly: adminsOnly, mail: row.Mail}
	return s.issueInvite(ctx, row.Email, row.Role, from, terms)
}

// Bootstrap creates an invitation without a caller and returns its link,
// also for an existing account. Only the operator command `aiyori invite`
// uses it, to let the first admin in and to recover the accounts no admin
// may (recoverable); it runs with access to the server, which is its
// authorization. A compliance account or a guest it only recovers, a
// guest with the terms it has (guestRecovery).
func (s *Service) Bootstrap(ctx context.Context, email string, role identity.Role) (IssuedInvite, error) {
	if role.NeedsAdminToGrant() && role != identity.RoleAdmin && role != identity.RoleCompliance && role != identity.RoleGuest {
		return IssuedInvite{}, fmt.Errorf("%w: role: the operator invites an admin or a member and recovers a guest or compliance account", identity.ErrInvalidInput)
	}
	return s.issueInvite(ctx, email, role, issuer{admin: true, adminsOnly: true}, GuestTerms{})
}

// FirstAdmin is Bootstrap of an admin while the workspace has no enabled
// admin, ErrHasAdmin after. An instance's configuration runs it on every
// deploy (`aiyori invite -once`, ADR 0034), so it invites until the
// first admin redeems a link; each new link revokes the one before. The
// admins are locked in the invitation's transaction, so it cannot pass
// beside a role change that makes one.
func (s *Service) FirstAdmin(ctx context.Context, email string) (IssuedInvite, error) {
	return s.issueInvite(ctx, email, identity.RoleAdmin, issuer{admin: true, adminsOnly: true, firstAdmin: true}, GuestTerms{})
}

// issueInvite stores the invitation and returns its link, or mails it:
// always an admin's recovery, to the account's address, and a new
// person's when asked and the server sends mail.
func (s *Service) issueInvite(ctx context.Context, rawEmail string, role identity.Role, from issuer, terms GuestTerms) (IssuedInvite, error) {
	email, err := identity.NormalizeEmail(rawEmail)
	if err != nil {
		return IssuedInvite{}, err
	}
	if !role.Valid() {
		return IssuedInvite{}, fmt.Errorf("%w: unknown role %q", identity.ErrInvalidInput, role)
	}
	token, hash, err := identity.NewToken(s.kernel.Random())
	if err != nil {
		return IssuedInvite{}, err
	}
	now := s.kernel.Now()
	invite := identity.Invite{
		ID: uuid.New(), Email: email, Role: role, TokenHash: hash, CreatedBy: from.by,
		CreatedAt: now, ExpiresAt: now.Add(s.kernel.Settings().InviteLifetime),
		AdminOnly:  from.adminsOnly || role.NeedsAdminToGrant(),
		ChannelIDs: terms.ChannelIDs, GuestUntil: terms.Until,
	}
	// The checks and the insert share a transaction, and the store keeps
	// one pending invitation per address, so concurrent invitations cannot
	// both pass.
	var recovered *identity.User
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if recovered, err = s.admitted(ctx, tx, &invite, from); err != nil {
			return err
		}
		invite.Mailed = from.by != nil && (recovered != nil ||
			from.mail && role != identity.RoleGuest && s.kernel.AccountMail() != nil)
		if invite.Mailed {
			invite.MailState = identity.MailSending
		}
		if err := s.insertInvite(ctx, tx, invite, from.admin); err != nil {
			return err
		}
		return s.queued(ctx, tx, invite)
	})
	if err != nil {
		return IssuedInvite{}, err
	}
	details := map[string]string{"role": string(role), "recovery": strconv.FormatBool(recovered != nil)}
	by := identity.Principal{}
	if from.by != nil {
		by = identity.Principal{UserID: *from.by, KeyID: from.key}
	} else {
		details["by"] = "operator"
	}
	s.kernel.Record(ctx, by, audit.InviteCreated, "invites/"+invite.ID.String(), details)
	link := s.kernel.Settings().PublicURL.JoinPath("join")
	link.Fragment = token
	if !invite.Mailed {
		return IssuedInvite{Invite: invite, Link: link.String()}, nil
	}
	return IssuedInvite{Invite: invite, Mailed: true}, nil
}

// queued tells, in the invitation's transaction, the job that mails its
// link when it is mailed (InviteMailQueued, SendMails), and the admins'
// open lists of invitations.
func (s *Service) queued(ctx context.Context, tx Store, invite identity.Invite) error {
	if invite.Mailed {
		if err := tx.Emit(ctx, identity.Event{Type: identity.InviteMailQueued, Topic: identity.ServerTopic}); err != nil {
			return err
		}
	}
	return identity.EmitToAdmins(ctx, tx, identity.InvitesChanged)
}

// invitable checks the address's account and returns it when the
// invitation recovers it: none for a member's invitation; for an admin's
// or the operator's, an enabled one with the invitation's role, since an
// invitation for an existing account only adds a passkey and changes no
// role. The operator invites a compliance account or a guest only to
// recover it, a guest with the terms it has (guestRecovery).
func (s *Service) invitable(ctx context.Context, tx Store, invite *identity.Invite, from issuer) (*identity.User, error) {
	existing, err := tx.UserByEmail(ctx, invite.Email)
	switch {
	case errors.Is(err, identity.ErrNotFound) && from.by == nil && (invite.Role == identity.RoleCompliance || invite.Role == identity.RoleGuest):
		return nil, fmt.Errorf("%w: role: the operator recovers a %s account; an admin invites a new one", identity.ErrInvalidInput, invite.Role)
	case errors.Is(err, identity.ErrNotFound):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("look up account: %w", err)
	case !from.admin:
		return nil, errNotInvitable
	case existing.Disabled:
		return nil, errAccountDisabled
	case existing.Role != invite.Role:
		return nil, fmt.Errorf("%w: role: the account has the role %s", identity.ErrInvalidInput, existing.Role)
	case from.by != nil:
		if err := s.recoverable(ctx, tx, existing); err != nil {
			return nil, err
		}
	case invite.Role == identity.RoleGuest:
		if err := guestRecovery(ctx, tx, invite, existing); err != nil {
			return nil, err
		}
	}
	return &existing, nil
}

// recoverable checks that an admin may recover the account: the link goes
// by mail to its address and is never returned, so an admin cannot sign
// in as the person and read their private channels.
func (s *Service) recoverable(ctx context.Context, tx Store, u identity.User) error {
	if u.Role == identity.RoleAdmin || u.Role == identity.RoleCompliance {
		return errOperatorRecovers
	}
	switch _, err := tx.ManagedAccount(ctx, u.ID); {
	case err == nil:
		return errOperatorRecovers
	case !errors.Is(err, identity.ErrNotFound):
		return fmt.Errorf("look up the account's provider: %w", err)
	}
	// Only a mailbox the person proved theirs: an admin who handed over the
	// link, imported the account or holds a provider's SCIM token could
	// have chosen the address.
	confirmed, err := tx.EmailConfirmed(ctx, u.ID)
	if err != nil {
		return fmt.Errorf("look up whether the address is confirmed: %w", err)
	}
	if !confirmed {
		return errOperatorRecovers
	}
	if s.kernel.AccountMail() == nil {
		return errNoMail
	}
	return nil
}

// insertInvite stores invite as the address's one pending invitation. An
// admin's replaces a pending one; a member's is refused while one is
// pending, so it never revokes someone else's. Expired ones go first, as
// they no longer count.
func (s *Service) insertInvite(ctx context.Context, tx Store, invite identity.Invite, admin bool) error {
	revoke := tx.RevokeExpiredInvites
	if admin {
		revoke = tx.RevokePendingInvites
	}
	if err := revoke(ctx, invite.Email, invite.CreatedAt); err != nil {
		return fmt.Errorf("revoke invitations: %w", err)
	}
	err := tx.InsertInvite(ctx, invite)
	switch {
	case errors.Is(err, identity.ErrPendingInvite) && admin:
		return fmt.Errorf("%w: email: another invitation for it was just issued; try again", identity.ErrInvalidInput)
	case errors.Is(err, identity.ErrPendingInvite):
		return errNotInvitable
	case err != nil:
		return fmt.Errorf("store invitation: %w", err)
	}
	return nil
}

// IssuedInvite is a new invitation and its link. The link holds the token
// after "#", so it never reaches a server log or a Referer header. An
// admin's recovery has no link: it went by mail to the account (Mailed).
type IssuedInvite struct {
	Invite identity.Invite
	Link   string
	Mailed bool
}
