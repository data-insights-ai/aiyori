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
// messages they left unread for missed (15 or 60 minutes; 0 for none). While the address of their account is not the one
// they confirmed, a confirmation link goes to it after the change
// commits, so no transaction waits for the SMTP server; should the mail
// fail, the link may go again at once.
func (s *Service) SetDigest(ctx context.Context, hour int, missed time.Duration) error {
	if err := checkDigest(hour, missed); err != nil {
		return err
	}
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
	if c.Email == "" {
		return fmt.Errorf("%w: digest: the account has no address", delivery.ErrConflict)
	}
	var link *confirmation
	err = s.Change(ctx, func(d *delivery.Choice) error {
		d.DigestHour, d.MissedEvery = hour, missed
		link = s.newConfirmation(d, c)
		return nil
	})
	if err != nil || link == nil {
		return err
	}
	if err := s.Mail.Send(ctx, link.mail); err != nil {
		undo := s.Change(ctx, func(d *delivery.Choice) error {
			if subtle.ConstantTimeCompare(d.TokenHash, link.hash) == 1 {
				d.TokenSentAt = time.Time{}
			}
			return nil
		})
		return errors.Join(err, undo)
	}
	return nil
}

// confirmation is a link to mail and the hash of its token.
type confirmation struct {
	mail delivery.Mail
	hash []byte
}

// newConfirmation stores a new token in d and returns its mail, when the
// address is not confirmed and no link went to it within resendAfter;
// nil otherwise.
func (s *Service) newConfirmation(d *delivery.Choice, c delivery.Contact) *confirmation {
	address, now := delivery.AddressHash(c.Email), s.Now()
	if subtle.ConstantTimeCompare(d.AddressHash, address) == 1 ||
		subtle.ConstantTimeCompare(d.TokenAddress, address) == 1 && now.Sub(d.TokenSentAt) < resendAfter {
		return nil
	}
	raw := make([]byte, tokenBytes)
	_, _ = rand.Read(raw) // crypto/rand never fails
	token := base64.RawURLEncoding.EncodeToString(raw)
	sum := apikey.Hash(token)
	d.TokenHash, d.TokenAddress, d.TokenSentAt = sum[:], address, now
	link := s.PublicURL + "/settings/notifications#digest=" + token
	return &confirmation{hash: sum[:], mail: delivery.Mail{
		To: c.Email, Subject: texts.Say(c.Language, "confirm.subject"), Text: texts.Say(c.Language, "confirm.body", s.Host(), link),
	}}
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
// each (ClaimDigest); a mail that fails may go again on the next round.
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
		ok, err := s.digest(ctx, d, settings[d.UserID])
		sent, errs = sent+count(ok), append(errs, err)
		if away[d.UserID] {
			ok, err = s.missed(ctx, d, settings[d.UserID])
			sent, errs = sent+count(ok), append(errs, err)
		}
	}
	return sent, errors.Join(errs...)
}

// digest sends one person's digest when it is due.
func (s *Service) digest(ctx context.Context, d delivery.Choice, st notify.Settings) (bool, error) {
	now := s.Now()
	local := now.In(st.Location())
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	if d.DigestHour < 0 || local.Hour() < d.DigestHour || !d.SentOn.Before(day) || st.Status(now).Active {
		return false, nil
	}
	c, err := s.Directory.Contact(ctx, d.UserID)
	if errors.Is(err, delivery.ErrNotFound) || err == nil && subtle.ConstantTimeCompare(delivery.AddressHash(c.Email), d.AddressHash) != 1 {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	claimed, err := s.Store.ClaimDigest(ctx, d.UserID, day)
	if err != nil || !claimed {
		return false, err
	}
	m, ok, err := s.digestMail(ctx, d, st, c)
	if err == nil && ok {
		err = s.Mail.Send(ctx, m)
	}
	switch {
	case errors.Is(err, delivery.ErrConflict): // the server may not mail them (an allowlist); not again today
		return false, nil
	case err != nil:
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
	text := digestText(digestParts{inbox: in, names: names, language: c.Language, base: s.PublicURL, hour: d.DigestHour, zone: st.TimeZone})
	return delivery.Mail{To: c.Email, Subject: texts.Say(c.Language, "digest.subject"), Text: text}, true, nil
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
