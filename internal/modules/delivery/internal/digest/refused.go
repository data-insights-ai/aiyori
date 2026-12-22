// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package digest

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// confirmed is whom a mail of d goes to now: the person's account, while
// its address is the one they confirmed and the mail server did not
// refuse it today; false when no mail goes.
func (s *Service) confirmed(ctx context.Context, d delivery.Choice, st notify.Settings) (delivery.Contact, bool, error) {
	c, err := s.Directory.Contact(ctx, d.UserID)
	if errors.Is(err, delivery.ErrNotFound) {
		return delivery.Contact{}, false, nil
	}
	if err != nil {
		return delivery.Contact{}, false, err
	}
	ok := subtle.ConstantTimeCompare(delivery.AddressHash(c.Email), d.AddressHash) == 1 && !s.refusedToday(d, c, st)
	return c, ok, nil
}

// refusedToday tells whether the mail server refused the person's address
// on this day of their time zone: a mailbox tried again and again harms
// the sender's reputation.
func (s *Service) refusedToday(d delivery.Choice, c delivery.Contact, st notify.Settings) bool {
	at := d.Refused(c.Email)
	if at.IsZero() {
		return false
	}
	zone := st.Location()
	return at.In(zone).Format(time.DateOnly) == s.Now().In(zone).Format(time.DateOnly)
}

// mailed keeps what the mail server answered to a mail to c: refused, the
// person sees since when and an operator finds the reason in the log;
// taken, an earlier refusal is over. d is changed too, for a mail of the
// same round. Any other error comes back.
func (s *Service) mailed(ctx context.Context, d *delivery.Choice, c delivery.Contact, answer error) error {
	refused := errors.Is(answer, delivery.ErrRefused)
	switch {
	case refused:
		s.Logger.WarnContext(ctx, "the mail server refused an address; no mail to it before tomorrow",
			slog.String("user_id", d.UserID.String()), slog.Any("error", answer))
	case answer != nil || d.RefusedAt.IsZero():
		return answer
	}
	d.RefusedAt, d.RefusedAddress = time.Time{}, nil
	if refused {
		d.RefusedAt, d.RefusedAddress = s.Now(), delivery.AddressHash(c.Email)
	}
	as := identity.WithPrincipal(ctx, identity.Principal{UserID: d.UserID, Role: c.Role})
	return s.Change(as, func(stored *delivery.Choice) error {
		stored.RefusedAt, stored.RefusedAddress = d.RefusedAt, d.RefusedAddress
		return nil
	})
}
