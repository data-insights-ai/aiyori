// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package digest

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery/internal/letter"

	"github.com/bds421/rho-kit/security/v2/apikey"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// How the digest's address is confirmed: a link of a mail, valid for
// tokenLifetime, sent again at most every resendAfter.
const (
	tokenLifetime = 24 * time.Hour
	resendAfter   = 10 * time.Minute
	tokenBytes    = 32
)

// SetDigest sets the caller's digest: the daily mail at an hour of their
// time zone (-1 for none) and the mail of the mentions and direct
// messages they left unread for missed (15 or 60 minutes; 0 for none).
// While the address of their account is not the one they confirmed, a
// confirmation link is queued after the change commits and a job mails
// it (SendConfirmation), so no request waits for the SMTP server; should
// the queue refuse it, the link may be asked for again at once. An address
// the mail server refused today gets none until tomorrow.
func (s *Service) SetDigest(ctx context.Context, hour int, missed time.Duration) error {
	if err := checkDigest(hour, missed); err != nil {
		return err
	}
	me, err := delivery.Caller(ctx)
	if err != nil {
		return err
	}
	if s.Mail == nil || s.Confirmations == nil {
		return fmt.Errorf("%w: digest: this server sends no mail", delivery.ErrConflict)
	}
	c, err := s.Directory.Contact(ctx, me)
	if err != nil {
		return err
	}
	if c.Email == "" {
		return fmt.Errorf("%w: digest: the account has no address", delivery.ErrConflict)
	}
	settings, err := s.Notify.SettingsOf(ctx, []uuid.UUID{me})
	if err != nil {
		return err
	}
	queued := false
	err = s.Change(ctx, func(d *delivery.Choice) error {
		d.DigestHour, d.MissedEvery = hour, missed
		queued = !s.refusedToday(*d, c, settings[me]) && s.queueConfirmation(d, c)
		return nil
	})
	if err != nil || !queued {
		return err
	}
	if err := s.Confirmations.Queue(ctx, me); err != nil {
		undo := s.Change(ctx, func(d *delivery.Choice) error {
			if d.TokenHash == nil {
				d.TokenSentAt = time.Time{}
			}
			return nil
		})
		return errors.Join(err, undo)
	}
	return nil
}

// queueConfirmation marks a link as due for the address, when it is not
// confirmed and no link went to it within resendAfter: the address and
// the time, with no token yet, which voids a link sent before.
func (s *Service) queueConfirmation(d *delivery.Choice, c delivery.Contact) bool {
	address, now := delivery.AddressHash(c.Email), s.Now()
	if subtle.ConstantTimeCompare(d.AddressHash, address) == 1 ||
		subtle.ConstantTimeCompare(d.TokenAddress, address) == 1 && now.Sub(d.TokenSentAt) < resendAfter {
		return false
	}
	d.TokenHash, d.TokenAddress, d.TokenSentAt = nil, address, now
	return true
}

// SendConfirmation mails the person's confirmation link that SetDigest
// queued, run by the job: a short transaction makes the token and stores
// its hash, then the mail goes with no transaction open. Each attempt
// makes a new token, which voids the one before: an attempt runs again
// only when the one before did not finish, so its link may never have
// arrived. Nothing is sent when the address is confirmed, changed since
// or the person is gone; an address the mail server refuses is remembered
// (refused) and ends the job.
func (s *Service) SendConfirmation(ctx context.Context, userID uuid.UUID) error {
	if s.Mail == nil {
		return nil
	}
	c, err := s.Directory.Contact(ctx, userID)
	if errors.Is(err, delivery.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	brand, err := s.Directory.Brand(ctx)
	if err != nil {
		return err
	}
	as := identity.WithPrincipal(ctx, identity.Principal{UserID: userID, Role: c.Role})
	link, saved := "", delivery.Choice{}
	err = s.Change(as, func(d *delivery.Choice) error {
		address := delivery.AddressHash(c.Email)
		if subtle.ConstantTimeCompare(d.TokenAddress, address) != 1 || subtle.ConstantTimeCompare(d.AddressHash, address) == 1 {
			return nil
		}
		raw := make([]byte, tokenBytes)
		_, _ = rand.Read(raw) // crypto/rand never fails
		token := base64.RawURLEncoding.EncodeToString(raw)
		sum := apikey.Hash(token)
		d.TokenHash, d.TokenSentAt = sum[:], s.Now()
		saved = *d
		link = s.PublicURL + "/settings/notifications#digest=" + token
		return nil
	})
	if err != nil || link == "" {
		return err
	}
	err = s.Mail.Send(ctx, ConfirmLetter(brand, s.Host(), c.Language, link).Mail(c.Email))
	return s.mailed(ctx, &saved, c, err)
}

// ConfirmLetter is the mail of a digest's confirmation link.
func ConfirmLetter(brand delivery.Brand, host, language, link string) letter.Letter {
	all := []any{letter.Name(brand.Name), host}
	return letter.Letter{
		Language: language, Brand: brand, Host: host,
		Subject: texts.Say(language, "confirm.subject", all...),
		Intro:   []string{texts.Say(language, "confirm.intro", all...)},
		Action: &letter.Action{
			Lead: texts.Say(language, "confirm.lead"), Label: texts.Say(language, "confirm.action"), URL: link,
		},
		Outro:  []string{texts.Say(language, "confirm.outro")},
		Footer: []string{texts.Say(language, "confirm.why", all...)},
	}
}

// EndDigest turns the caller's digest off; a confirmed address stays
// confirmed for turning it on again.
func (s *Service) EndDigest(ctx context.Context) error {
	return s.Change(ctx, func(d *delivery.Choice) error {
		d.DigestHour, d.MissedEvery = -1, 0
		return nil
	})
}

// ConfirmDigest confirms the caller's address with the token of the
// mail: valid for tokenLifetime and for the address it went to only.
func (s *Service) ConfirmDigest(ctx context.Context, token string) error {
	me, err := delivery.Caller(ctx)
	if err != nil {
		return err
	}
	if s.Mail == nil {
		return fmt.Errorf("%w: digest: this server sends no mail", delivery.ErrConflict)
	}
	c, err := s.Directory.Contact(ctx, me)
	if err != nil {
		return err
	}
	return s.Change(ctx, func(d *delivery.Choice) error {
		sum := apikey.Hash(token)
		address := delivery.AddressHash(c.Email)
		if d.TokenHash == nil || subtle.ConstantTimeCompare(d.TokenHash, sum[:]) != 1 ||
			subtle.ConstantTimeCompare(d.TokenAddress, address) != 1 || s.Now().Sub(d.TokenSentAt) > tokenLifetime {
			return fmt.Errorf("%w: token: not valid, expired or for another address", delivery.ErrInvalidInput)
		}
		d.AddressHash, d.TokenHash, d.TokenAddress, d.TokenSentAt = address, nil, nil, time.Time{}
		return nil
	})
}

// SendDigests sends the digests and missed mails that are due and returns
// how many went: each person's digest once a day, from their hour on, outside their do not
// disturb, to the address they confirmed and only while their account
// still has it, and only when something is unread. One replica sends
// each (ClaimDigest); a mail that fails may go again on the next round,
// one to an address the mail server refuses not before the next day.
func (s *Service) SendDigests(ctx context.Context) (int, error) {
	if s.Mail == nil {
		return 0, nil
	}
	on, err := s.Store.DigestsOn(ctx)
	if err != nil {
		return 0, err
	}
	ids := make([]uuid.UUID, len(on))
	for i, d := range on {
		ids[i] = d.UserID
	}
	settings, err := s.Notify.SettingsOf(ctx, ids)
	if err != nil {
		return 0, err
	}
	// Without presence no missed mail goes this round; the digests do, and
	// the round's error says why.
	away, err := s.away(ctx, on)
	sent, errs := 0, []error{err}
	for _, d := range on {
		ok, err := s.digest(ctx, &d, settings[d.UserID])
		sent, errs = sent+count(ok), append(errs, err)
		if away[d.UserID] {
			ok, err = s.missed(ctx, d, settings[d.UserID])
			sent, errs = sent+count(ok), append(errs, err)
		}
	}
	return sent, errors.Join(errs...)
}

// digest sends one person's digest when it is due; what the mail server
// answered is kept in d.
func (s *Service) digest(ctx context.Context, d *delivery.Choice, st notify.Settings) (bool, error) {
	now := s.Now()
	local := now.In(st.Location())
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	if d.DigestHour < 0 || local.Hour() < d.DigestHour || !d.SentOn.Before(day) || st.Status(now).Active {
		return false, nil
	}
	c, ok, err := s.confirmed(ctx, *d, st)
	if err != nil || !ok {
		return false, err
	}
	claimed, err := s.Store.ClaimDigest(ctx, d.UserID, day)
	if err != nil || !claimed {
		return false, err
	}
	m, ok, err := s.digestMail(ctx, *d, st, c)
	if err == nil && ok {
		err = s.Mail.Send(ctx, m)
		if ok = err == nil; ok || errors.Is(err, delivery.ErrRefused) {
			err = s.mailed(ctx, d, c, err)
			return ok, err
		}
	}
	if err != nil {
		return false, errors.Join(err, s.Store.ReleaseDigest(ctx, d.UserID, day, d.SentOn))
	}
	return ok, nil
}

// digestMail is the person's inbox as a mail; false when nothing is
// unread. It reads as the person, so they see what they may read.
func (s *Service) digestMail(ctx context.Context, d delivery.Choice, st notify.Settings, c delivery.Contact) (delivery.Mail, bool, error) {
	as := identity.WithPrincipal(ctx, identity.Principal{UserID: d.UserID, Role: c.Role})
	in, err := s.Notify.Inbox(as)
	if err != nil {
		return delivery.Mail{}, false, err
	}
	if empty(in) {
		return delivery.Mail{}, false, nil
	}
	names, err := s.Directory.Places(ctx, d.UserID, listed(in))
	if err != nil {
		return delivery.Mail{}, false, err
	}
	brand, err := s.Directory.Brand(ctx)
	if err != nil {
		return delivery.Mail{}, false, err
	}
	l := DigestLetter(DigestParts{
		Inbox: in, Names: names, Language: c.Language, Brand: brand, Base: s.PublicURL, Host: s.Host(), Hour: d.DigestHour, Zone: st.TimeZone,
	})
	return l.Mail(c.Email), true, nil
}

// RunDigests sends the digests that are due every interval until ctx
// ends; a round that fails is logged and the next one tries again.
func (s *Service) RunDigests(ctx context.Context, logger *slog.Logger, every time.Duration) error {
	return module.Every(ctx, every, func(ctx context.Context) {
		n, err := s.SendDigests(ctx)
		if err != nil && ctx.Err() == nil {
			logger.LogAttrs(ctx, slog.LevelWarn, "email digest", slog.Any("error", err))
		}
		if n > 0 {
			logger.LogAttrs(ctx, slog.LevelInfo, "email digests sent", slog.Int("count", n))
		}
	})
}
