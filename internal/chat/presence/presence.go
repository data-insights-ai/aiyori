// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package presence

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// PresenceState is how present a person is. An assistant has none: it is
// neither at its desk nor away, it answers when addressed, so presence
// lists no assistant and the web app shows it no dot. Shown as online it
// would also be woken by every <@here>.
type PresenceState string

// The states. Online: a realtime connection and activity within AwayAfter.
// Away: connected without recent activity. Offline: no connection.
const (
	Online  PresenceState = "online"
	Away    PresenceState = "away"
	Offline PresenceState = "offline"
)

// presenceTimes are the durations of presence and typing.
type presenceTimes struct {
	// connection is how long a connection counts without being renewed;
	// the api renews its connections well within it (KeepPresence).
	connection time.Duration
	// away is how long activity counts.
	away time.Duration
	// attending is how long activity in a focused window holds back web
	// push (Attending). The web app reports input at most once a minute,
	// so two minutes cover someone at work, and it reports losing the
	// focus at once.
	attending time.Duration
	// typing is the shortest time between two typing events of one person
	// in one channel.
	typing time.Duration
}

var defaultPresenceTimes = presenceTimes{connection: DefaultConnectionTTL, away: 5 * time.Minute, attending: 2 * time.Minute, typing: 3 * time.Second}

// DefaultConnectionTTL is how long a realtime connection counts unless it
// is renewed; callers of KeepPresence renew more often.
const DefaultConnectionTTL = time.Minute

// WithLive gives the service where presence is kept and how ephemeral
// events go out; without it presence and typing fail.
func WithLive(live Live, publisher Publisher) Option {
	return func(s *Service) { s.live, s.publisher = live, publisher }
}

var errNoLive = errors.New("presence: presence is not configured (WithLive)")

func (s *Service) tracked() error {
	if s.live == nil || s.publisher == nil {
		return errNoLive
	}
	return nil
}

// Connected records a realtime connection of an account; connecting
// counts as activity. internal/app calls it when the node accepts one.
func (s *Service) Connected(ctx context.Context, c Connection) error {
	if err := s.tracked(); err != nil {
		return err
	}
	now := s.k.Now()
	first, err := s.live.Connect(ctx, c, now, now.Add(s.times.connection))
	if err != nil {
		return fmt.Errorf("record connection: %w", err)
	}
	wasIdle, err := s.live.Touch(ctx, c.UserID, now, now.Add(s.times.away))
	if err != nil {
		return fmt.Errorf("record activity: %w", err)
	}
	if first || wasIdle {
		return s.tellPresence(ctx, c.UserID)
	}
	return nil
}

// Disconnected forgets a realtime connection.
func (s *Service) Disconnected(ctx context.Context, c Connection) error {
	if err := s.tracked(); err != nil {
		return err
	}
	last, err := s.live.Disconnect(ctx, c, s.k.Now())
	if err != nil {
		return fmt.Errorf("forget connection: %w", err)
	}
	if last {
		return s.tellPresence(ctx, c.UserID)
	}
	return nil
}

// KeepPresence renews the connections a replica holds and queues the
// states of accounts whose connections or activity ended, for FlushStates:
// the server notices going away and a replica that died, no browser has
// to ask.
func (s *Service) KeepPresence(ctx context.Context, conns []Connection) error {
	if err := s.tracked(); err != nil {
		return err
	}
	now := s.k.Now()
	if len(conns) > 0 {
		if err := s.live.Renew(ctx, conns, now.Add(s.times.connection)); err != nil {
			return fmt.Errorf("renew connections: %w", err)
		}
	}
	offline, idle, err := s.live.Sweep(ctx, now)
	if err != nil {
		return fmt.Errorf("sweep presence: %w", err)
	}
	if err := s.tellPresence(ctx, offline...); err != nil {
		return err
	}
	if len(idle) == 0 {
		return nil
	}
	// Going idle without a connection changes nothing: they were offline.
	// Not knowing, it tells of all of them rather than lose one.
	live, err := s.live.Liveness(ctx, idle, now)
	if err != nil {
		s.changed.add(idle...)
		return fmt.Errorf("read presence: %w", err)
	}
	connected := slices.DeleteFunc(slices.Clone(idle), func(id uuid.UUID) bool { return !live[id].Connected })
	return s.tellPresence(ctx, connected...)
}

// ReportActivity says whether the caller uses Aiyori in a focused window.
// Focused keeps them online rather than away and attending (Attending);
// not focused, the window lost the focus, went to the background or
// closed, ends attending at once and leaves online and away to time. Only a session reports it: an API key
// works for its owner, often an assistant or a script, and keeps nobody
// at their desk.
func (s *Service) ReportActivity(ctx context.Context, focused bool) error {
	if err := s.tracked(); err != nil {
		return err
	}
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if p.ViaKey() {
		return fmt.Errorf("%w: activity is reported by a session", chat.ErrForbidden)
	}
	now := s.k.Now()
	until := now
	if focused {
		until = now.Add(s.times.attending)
	}
	if err := s.live.Attend(ctx, p.UserID, now, until); err != nil {
		return fmt.Errorf("record attending: %w", err)
	}
	if !focused {
		return nil
	}
	wasIdle, err := s.live.Touch(ctx, p.UserID, now, now.Add(s.times.away))
	if err != nil {
		return fmt.Errorf("record activity: %w", err)
	}
	if wasIdle {
		return s.tellPresence(ctx, p.UserID)
	}
	return nil
}

func (l Liveness) state() PresenceState {
	switch {
	case !l.Connected:
		return Offline
	case l.Active:
		return Online
	}
	return Away
}

// Online returns those of userIDs who are online now: connected and
// active, not away; assistants never. known is false without WithLive,
// when presence is not tracked. It checks no caller: <@here> asks it for
// the members of a conversation the caller already posts in.
func (s *Service) Online(ctx context.Context, userIDs []uuid.UUID) (online []uuid.UUID, known bool, err error) {
	if s.tracked() != nil {
		return nil, false, nil
	}
	people, err := s.withoutAssistants(ctx, userIDs)
	if err != nil {
		return nil, false, err
	}
	live, err := s.live.Liveness(ctx, people, s.k.Now())
	if err != nil {
		return nil, false, fmt.Errorf("read presence: %w", err)
	}
	for _, id := range people {
		if live[id].state() == Online {
			online = append(online, id)
		}
	}
	// Who appears offline is not here for <@here> either.
	hidden, err := s.appearingOffline(ctx, online)
	if err != nil {
		return nil, false, err
	}
	return slices.DeleteFunc(online, func(id uuid.UUID) bool { return slices.Contains(hidden, id) }), true, nil
}

// withoutAssistants drops the assistants from ids; they have no presence.
func (s *Service) withoutAssistants(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	kinds, err := s.k.Accounts().Kinds(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("account kinds: %w", err)
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return kinds[id] == identity.KindAssistant }), nil
}

// Attending returns those of userIDs who use Aiyori right now: a focused
// window reported input within the last two minutes, did not lose the
// focus since, and its realtime connection lives. Web push waits for
// them, as Slack does while someone is active on the desktop; a window
// behind others, in the background, or in front of an empty desk holds
// back nothing. Without WithLive nobody attends. It checks no caller:
// delivery asks it before a push.
func (s *Service) Attending(ctx context.Context, userIDs []uuid.UUID) ([]uuid.UUID, error) {
	if s.tracked() != nil || len(userIDs) == 0 {
		return nil, nil
	}
	live, err := s.live.Liveness(ctx, userIDs, s.k.Now())
	if err != nil {
		return nil, fmt.Errorf("read presence: %w", err)
	}
	var attending []uuid.UUID
	for _, id := range userIDs {
		if live[id].Connected && live[id].Attending {
			attending = append(attending, id)
		}
	}
	return attending, nil
}
