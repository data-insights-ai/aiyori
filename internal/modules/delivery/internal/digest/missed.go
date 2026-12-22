// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package digest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/inbox"
)

// missedFirst bounds the first window of a person's missed mail.
const missedFirst = 24 * time.Hour

// checkDigest refuses an hour outside the day, an interval other than 15
// or 60 minutes, and a digest with neither.
func checkDigest(hour int, missed time.Duration) error {
	if hour < -1 || hour > 23 {
		return fmt.Errorf("%w: hour: 0 to 23", delivery.ErrInvalidInput)
	}
	if missed != 0 && missed != 15*time.Minute && missed != time.Hour {
		return fmt.Errorf("%w: missed: off, fifteenMinutes or hourly", delivery.ErrInvalidInput)
	}
	if hour < 0 && missed == 0 {
		return fmt.Errorf("%w: hour or missed: one of them", delivery.ErrInvalidInput)
	}
	return nil
}

// missed mails the mentions and direct messages the person left unread
// for a whole interval since the last such mail, as Mattermost and Slack
// mail them to one who is away: outside do not disturb, to the address
// they confirmed, never message text. A mention read within the interval
// is no news, nor is what arrived before the person last used Aiyori
// (away): only one who is away gets it. One replica sends each window
// (ClaimMissed).
func (s *Service) missed(ctx context.Context, d delivery.Choice, st notify.Settings) (bool, error) {
	now := s.Now()
	since, until, due := missedWindow(d, now)
	if !due || st.Status(now).Active {
		return false, nil
	}
	c, ok, err := s.confirmed(ctx, d, st)
	if err != nil || !ok {
		return false, err
	}
	as := identity.WithPrincipal(ctx, identity.Principal{UserID: d.UserID, Role: c.Role})
	in, err := s.Notify.Inbox(as)
	if err != nil {
		return false, err
	}
	news := missedIn(in, st, since, until)
	if news.Direct, err = s.missedDirect(as, d.UserID, in.Direct, since, until); err != nil {
		return false, err
	}
	if empty(news) {
		return false, nil
	}
	if claimed, err := s.Store.ClaimMissed(ctx, d.UserID, until); err != nil || !claimed {
		return false, err
	}
	err = s.sendMissed(ctx, d, st, c, news)
	if sent := err == nil; sent || errors.Is(err, delivery.ErrRefused) {
		return sent, s.mailed(ctx, &d, c, err)
	}
	return false, errors.Join(err, s.Store.ReleaseMissed(ctx, d.UserID, until, d.MissedUntil))
}

// away is who of those with a missed mail on does not use Aiyori right
// now (delivery.Presence), asked once a round. The windows of those who
// do start again now, in one statement (RestartMissed): what came before
// they left is no news, as Mattermost and Slack mail only one who is away.
// On an error nobody is away, so no missed mail goes this round.
func (s *Service) away(ctx context.Context, on []delivery.Choice) (map[uuid.UUID]bool, error) {
	var ids []uuid.UUID
	for _, d := range on {
		if d.MissedEvery > 0 {
			ids = append(ids, d.UserID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	attending, err := s.Presence.Attending(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("missed mail: presence: %w", err)
	}
	if len(attending) > 0 {
		if err := s.Store.RestartMissed(ctx, attending, s.Now()); err != nil {
			return nil, fmt.Errorf("missed mail: restart: %w", err)
		}
	}
	out := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		out[id] = !slices.Contains(attending, id)
	}
	return out, nil
}

// count is one for a mail sent.
func count(sent bool) int {
	if sent {
		return 1
	}
	return 0
}

// missedWindow is the window a missed mail covers now: what arrived up
// to an interval ago, since the last window's end (at most missedFirst
// back); not due when off or within an interval of the last.
func missedWindow(d delivery.Choice, now time.Time) (since, until time.Time, due bool) {
	if d.MissedEvery == 0 {
		return since, until, false
	}
	until = now.Add(-d.MissedEvery)
	since = d.MissedUntil
	if since.IsZero() || until.Sub(since) > missedFirst {
		since = until.Add(-missedFirst)
	}
	return since, until, until.Sub(d.MissedUntil) >= d.MissedEvery
}

func (s *Service) sendMissed(ctx context.Context, d delivery.Choice, st notify.Settings, c delivery.Contact, news inbox.Inbox) error {
	names, err := s.Directory.Places(ctx, d.UserID, listed(news))
	if err != nil {
		return err
	}
	brand, err := s.Directory.Brand(ctx)
	if err != nil {
		return err
	}
	l := DigestLetter(DigestParts{
		Inbox: news, Names: names, Language: c.Language, Brand: brand, Base: s.PublicURL, Host: s.Host(), Zone: st.TimeZone,
		Missed: int(d.MissedEvery / time.Minute),
	})
	return s.Mail.Send(ctx, l.Mail(c.Email))
}

// missedDirect are the unread direct conversations with an unread message
// that arrived in (since, until]. Chat is asked only about one that went
// on after it, whose last message says nothing of the ones before: a talk
// that never pauses for the interval is mailed too.
func (s *Service) missedDirect(ctx context.Context, userID uuid.UUID, direct []notify.Conversation, since, until time.Time) ([]notify.Conversation, error) {
	var out []notify.Conversation
	for _, c := range direct {
		missed := c.LastMessageAt.After(since)
		if missed && c.LastMessageAt.After(until) {
			var err error
			if missed, err = s.Messages.UnreadIn(ctx, userID, c.ChannelID, since, until); err != nil {
				return nil, err
			}
		}
		if missed {
			out = append(out, c)
		}
	}
	return out, nil
}

// missedIn are the mentions of the inbox made in (since, until], those a
// muted conversation or do not disturb silenced left out, as web push
// leaves them out (notify.PushHeld): also one that a level of nothing
// silenced while do not disturb was on.
func missedIn(in inbox.Inbox, st notify.Settings, since, until time.Time) inbox.Inbox {
	within := func(t time.Time) bool { return t.After(since) && !t.After(until) }
	var out inbox.Inbox
	for _, n := range in.Mentions {
		if within(n.CreatedAt) && !pushless(n, st) {
			out.Mentions = append(out.Mentions, n)
		}
	}
	return out
}

// pushless is a mention web push holds back for its silence
// (notify.PushHeld): mute, do not disturb, or a level of nothing that was
// decided before do not disturb, which was on when it arrived.
func pushless(n notify.Notification, st notify.Settings) bool {
	switch n.Silenced {
	case notify.SilencedByMute, notify.SilencedByDND:
		return true
	case notify.SilencedByLevel:
		return st.QuietAt(n.CreatedAt, st.Location()) != ""
	}
	return false
}
