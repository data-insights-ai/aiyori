// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"

	"github.com/bds421/rho-kit/core/v2/redact"

	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identityhttp "github.com/data-insights-ai/aiyori/internal/identity/httpapi"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
)

// invite prints a one-time invitation link. It is how the first admin gets
// in, and how an account comes back that no admin may recover (an
// admin's, a compliance account, one a provider manages, any without a
// mail server): it runs as the operator (withOperator), and the audit log
// records the invitation as the operator's. Later invitations come from
// admins in the app. With -once it invites an admin only while the
// workspace has none, so an instance's configuration runs it on every
// deploy (ADR 0034); -mail sends the link to the address through the
// operator's mail server instead of printing it, so it reaches no log
// and no pod status.
func invite(logger *slog.Logger, args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("invite", flag.ContinueOnError)
	email := flags.String("email", "", "the address of the person to invite")
	role := flags.String("role", string(identity.RoleMember), "admin or member, or compliance or guest to recover such an account")
	once := flags.Bool("once", false, "invite an admin only while the workspace has none")
	mail := flags.Bool("mail", false, "mail the link to the address instead of printing it (SMTP_*)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *once && identity.Role(*role) != identity.RoleAdmin {
		return redact.Safe("invite: -once invites the first admin; use -role admin")
	}
	if *mail && !*once {
		return redact.Safe("invite: -mail sends the first admin's invitation; use it with -once")
	}
	return withOperator(logger, func(op operator) error {
		service := invitations.New(op.identity, op.store)
		// Bootstrap needs no ceremonies and no passkeys.
		issue := func(ctx context.Context) (invitations.IssuedInvite, error) {
			return service.Bootstrap(ctx, *email, identity.Role(*role))
		}
		if *once {
			issue = func(ctx context.Context) (invitations.IssuedInvite, error) { return service.FirstAdmin(ctx, *email) }
		}
		issued, err := issue(context.Background())
		if errors.Is(err, invitations.ErrHasAdmin) {
			logger.Info("no invitation: the workspace has an admin")
			return nil
		}
		if err != nil {
			return refusal(err)
		}
		logger.Info("invitation issued", slog.String("invite", issued.Invite.ID.String()), slog.String("role", string(issued.Invite.Role)))
		if *mail {
			return features.MailFirstAdmin(context.Background(), op.public, issued.Invite.Email, issued.Link, issued.Invite.ExpiresAt)
		}
		_, err = fmt.Fprintln(stdout, issued.Link)
		return err
	})
}

// refusal marks the text of an invitation's refusal safe to log, the
// same text the API answers any client with (identityhttp.Detail), so the
// operator reads why no link came; any other error keeps its text
// redacted. The refusals' texts must therefore never quote the address
// (personal data): they name the field and the rule.
func refusal(err error) error {
	if identityhttp.Detail(err) {
		return refusedInvite{err}
	}
	return err
}

// refusedInvite is a refusal whose whole text is safe to log
// (redact.SafeMessager); it unwraps to the refusal.
type refusedInvite struct{ err error }

func (r refusedInvite) Error() string       { return "invite: " + r.err.Error() }
func (r refusedInvite) SafeMessage() string { return r.Error() }
func (r refusedInvite) Unwrap() error       { return r.err }
