// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package accountmail is delivery's mail about a person's account: the
// link of an invitation or an admin's recovery (the core port
// identity.AccountMail), and the notices identity writes in the
// transaction of a change (identity.Notice), which a worker sends with
// retries when it hears identity.NoticeCreated: a new passkey, API key or
// sign-on link to the account's address, a provider's change of address
// to the address it replaced.
package accountmail

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/letter"
)

// MaxAttempts is how often a notice is tried before it is given up and
// audited: the worker's job is tried again with River's backoff, which
// spreads five attempts over about a quarter of an hour.
const MaxAttempts = 5

// Notices sends a person's pending notices with send, each by one worker
// at a time, and settles each by its outcome (identity/notices
// implements it).
type Notices interface {
	Send(ctx context.Context, userID uuid.UUID, send func(context.Context, identity.Notice) error, maxAttempts int) error
}

// Service mails a person about their account, on the module's facade.
type Service struct {
	*delivery.Service
	notices Notices
}

var _ identity.AccountMail = (*Service)(nil)

// NewService returns the part on the module's facade, whose Mail is set,
// and identity's notices.
func NewService(core *delivery.Service, notices Notices) *Service {
	return &Service{Service: core, notices: notices}
}

// Invitation implements identity.AccountMail, in the language of by, who
// invited. The log names the inviter, never the link.
func (s *Service) Invitation(ctx context.Context, by uuid.UUID, to, link string, until time.Time) error {
	language, err := s.Directory.Language(ctx, by)
	if err == nil {
		err = s.linkMail(ctx, to, language, "invitation", link, until)
	}
	if err != nil {
		s.Logger.WarnContext(ctx, "invitation mail failed", slog.String("by", by.String()), slog.Any("error", err))
	}
	return given(err)
}

// Recovery implements identity.AccountMail. The link goes nowhere else,
// and the log names the account, never the link.
func (s *Service) Recovery(ctx context.Context, userID uuid.UUID, link string, until time.Time) error {
	c, err := s.Directory.Contact(ctx, userID)
	if err == nil {
		err = s.linkMail(ctx, c.Email, c.Language, "recovery", link, until)
	}
	if err != nil {
		s.Logger.WarnContext(ctx, "recovery mail failed", slog.String("user", userID.String()), slog.Any("error", err))
	}
	return given(err)
}

// SendNotices sends the person's pending notices: one that failed is
// tried again with the job (the error) until MaxAttempts, then given up
// and audited by identity; one without a recipient (the account was
// disabled or erased since) is given up at once.
func (s *Service) SendNotices(ctx context.Context, userID uuid.UUID) error {
	return s.notices.Send(ctx, userID, s.sendNotice, MaxAttempts)
}

// sendNotice mails n in the person's language: a change of address to
// the address replaced, whether the account is enabled or not (the same
// change may have disabled it); the rest, a refused sign-on to an admin too,
// to the enabled account's address.
func (s *Service) sendNotice(ctx context.Context, n identity.Notice) error {
	err := s.mailNotice(ctx, n)
	if errors.Is(err, delivery.ErrNotFound) {
		return identity.ErrNoRecipient
	}
	if err != nil {
		s.Logger.WarnContext(ctx, "account notice failed", slog.String("user", n.UserID.String()),
			slog.String("notice", string(n.Kind)), slog.Any("error", err))
	}
	return given(err)
}

func (s *Service) mailNotice(ctx context.Context, n identity.Notice) error {
	if n.Kind == identity.NoticeAddressChanged {
		language, err := s.Directory.Language(ctx, n.UserID)
		if err != nil {
			return err
		}
		return s.mail(ctx, n.Previous, language, string(n.Kind))
	}
	c, err := s.Directory.Contact(ctx, n.UserID)
	if err != nil {
		return err
	}
	args := []any{n.Name}
	if n.Kind == identity.NoticeSignOnRefused {
		args = append(args, n.Previous)
	}
	return s.mail(ctx, c.Email, c.Language, string(n.Kind), args...)
}

// mail sends the notice key to to, in the workspace's name: its body's
// placeholders are the workspace's name and the server's host, then args.
func (s *Service) mail(ctx context.Context, to, language, key string, args ...any) error {
	brand, err := s.Directory.Brand(ctx)
	if err != nil {
		return err
	}
	return s.Mail.Send(ctx, Notice(brand, s.Host(), language, key, args...).Mail(to))
}

// linkMail sends the link mail key (an invitation or a recovery) to to.
func (s *Service) linkMail(ctx context.Context, to, language, key, link string, until time.Time) error {
	brand, err := s.Directory.Brand(ctx)
	if err != nil {
		return err
	}
	return s.Mail.Send(ctx, Link(brand, s.Host(), language, key, link, until).Mail(to))
}

// Notice is the letter of a notice: its body's paragraphs, and why the
// person gets it.
func Notice(brand delivery.Brand, host, language, key string, args ...any) letter.Letter {
	all := append([]any{letter.Name(brand.Name), host}, args...)
	return letter.Letter{
		Language: language, Brand: brand, Host: host,
		Subject: texts.Say(language, key+".subject", all...),
		Intro:   strings.Split(texts.Say(language, key+".body", all...), "\n\n"),
		Footer:  []string{texts.Say(language, why(key), all...)},
	}
}

// Link is the letter of an invitation's or a recovery's link, valid until
// until: the link is its one action.
func Link(brand delivery.Brand, host, language, key, link string, until time.Time) letter.Letter {
	all := []any{letter.Name(brand.Name), host, until.UTC().Format("2006-01-02 15:04")}
	return letter.Letter{
		Language: language, Brand: brand, Host: host,
		Subject: texts.Say(language, key+".subject", all...),
		Intro:   []string{texts.Say(language, key+".intro", all...)},
		Action:  &letter.Action{Lead: texts.Say(language, key+".lead", all...), Label: texts.Say(language, key+".action", all...), URL: link},
		Outro:   []string{texts.Say(language, key+".outro", all...)},
		Footer:  []string{texts.Say(language, why(key), all...)},
	}
}

// why is the text that says why a mail of key came: an invitation's and a
// recovery's their own, an admin's notice that they are one, the rest
// that it is about their account.
func why(key string) string {
	switch identity.NoticeKind(key) {
	case "invitation", "recovery":
		return key + ".why"
	case identity.NoticeSignOnRefused, identity.NoticeOAuthClientRegistered, identity.NoticeOAuthClientChanged:
		return "admin.why"
	}
	return "account.why"
}

// FirstAdmin mails the first admin's invitation for the operator's
// command (aiyori invite -once -mail), so the link reaches only the
// address and no log, pod status or terminal (ADR 0034). Nobody has a
// language yet and the workspace no name: it is in English, a fresh
// workspace's default, under Aiyori's.
func FirstAdmin(ctx context.Context, mail delivery.Mailer, host, to, link string, until time.Time) error {
	return mail.Send(ctx, Link(delivery.Brand{}, host, "en", "invitation", link, until).Mail(to))
}

// given marks a refused address as identity.ErrNoRecipient, so identity
// gives the mail up at once instead of trying it again.
func given(err error) error {
	if errors.Is(err, delivery.ErrRefused) {
		return fmt.Errorf("%w: %w", identity.ErrNoRecipient, err)
	}
	return err
}
