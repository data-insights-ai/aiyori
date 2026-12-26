// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify

import (
	"context"
	"errors"
	"time"
	"uuid"
)

// Delivery is the port of the delivery module, which sends web push and
// the email digest (docs/adr/0018-feature-modules.md): what notify shows
// of a person's choice in their preferences, and what it tells of their
// readings. Without the module neither
// is on (noDelivery).
type Delivery interface {
	// Of is the person's choice of push and digest.
	Of(ctx context.Context, userID uuid.UUID) (DeliveryView, error)
	// Read hears that a person read a conversation or thread up to a
	// message, so its alerts close on their other devices. The relay calls
	// it for every reading: it is one lookup when there is none.
	Read(ctx context.Context, seen Seen) error
}

// DeliveryView is what a person sees of their choice of push and digest.
type DeliveryView struct {
	Push bool
	// PushDelay is how long a notification may stay unread before it goes
	// to all their browsers, while they use Aiyori elsewhere too.
	PushDelay time.Duration
	// DigestHour is the hour of the person's time zone the digest goes
	// at, -1 when it is off.
	DigestHour int
	// DigestConfirmed: the account's address now is the one they
	// confirmed.
	DigestConfirmed bool
	// MissedEvery is how soon a mail lists the mentions and direct
	// messages left unread; 0 when off.
	MissedEvery time.Duration
	// MailRefusedAt is when the mail server last refused the account's
	// address, which gets no digest that day; zero while mail goes.
	MailRefusedAt time.Time
}

// The intervals of the missed mail by their names in the API.
var missedNames = map[string]time.Duration{"off": 0, "fifteenMinutes": 15 * time.Minute, "hourly": time.Hour}

// MissedEvery is the interval of a name of the API; false for none.
func MissedEvery(name string) (time.Duration, bool) {
	d, ok := missedNames[name]
	return d, ok
}

// MissedName is the API's name of an interval; "off" for 0.
func MissedName(every time.Duration) string {
	for name, d := range missedNames {
		if d == every {
			return name
		}
	}
	return "off"
}

// The push delays a person may choose by their names in the API: at once,
// after two or after five minutes.
var pushDelayNames = map[string]time.Duration{"immediately": 0, "twoMinutes": 2 * time.Minute, "fiveMinutes": 5 * time.Minute}

// PushDelayOf is the push delay of a name of the API; false for none.
func PushDelayOf(name string) (time.Duration, bool) {
	d, ok := pushDelayNames[name]
	return d, ok
}

// PushDelayName is the API's name of a push delay; "twoMinutes" for one
// it does not name.
func PushDelayName(d time.Duration) string {
	for name, at := range pushDelayNames {
		if at == d {
			return name
		}
	}
	return "twoMinutes"
}

// noDelivery is the port without the module: no push, no digest.
type noDelivery struct{}

func (noDelivery) Of(context.Context, uuid.UUID) (DeliveryView, error) {
	return DeliveryView{DigestHour: -1, PushDelay: pushDelayNames["twoMinutes"]}, nil
}

func (noDelivery) Read(context.Context, Seen) error { return nil }

// SetDelivery wires the delivery module's port; internal/app calls it
// before the api serves (corePorts).
func (s *Service) SetDelivery(d Delivery) { s.delivery = d }

// Check reports a port that is nil.
func (s *Service) Check() error {
	if s.delivery == nil {
		return errors.New("notify: the Delivery port is nil")
	}
	return nil
}

// Notification returns one notification, for a module that heard of it
// (notification.created). It checks no caller; ErrNotFound when it is
// gone.
func (s *Service) Notification(ctx context.Context, id uuid.UUID) (Notification, error) {
	return s.store.Notification(ctx, id)
}

// PushAllCandidates are the people who may get a push for every message
// of the conversation, more than PushingAll keeps: its members, or
// everyone whose push level for it may be all (Store.PushAllCandidates),
// by SmallerSide: the smaller side while one is under its probe, else
// the members. Every message asks, so a direct message costs its two
// people, a channel of thousands the few who chose all, and no message
// more than its conversation's members. Nobody for a conversation that
// is gone. It checks no caller.
func (s *Service) PushAllCandidates(ctx context.Context, channelID uuid.UUID) ([]uuid.UUID, error) {
	members := func(ctx context.Context, most int) (int, error) {
		return s.conversations.MemberCount(ctx, channelID, most)
	}
	holders := func(ctx context.Context, most int) (int, error) {
		return s.store.PushAllCandidateCount(ctx, channelID, most)
	}
	side, err := SmallerSide(ctx, members, holders)
	switch side {
	case SideMembers:
		ids, err := s.conversations.Members(ctx, channelID)
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return ids, err
	case SideHolders:
		return s.store.PushAllCandidates(ctx, channelID)
	}
	return nil, err
}

// SettingsOf returns the settings of ids, the defaults for those who
// changed none. It checks no caller.
func (s *Service) SettingsOf(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Settings, error) {
	all, err := s.store.SettingsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Settings, len(ids))
	for _, id := range ids {
		out[id] = SettingsFor(all, id)
	}
	return out, nil
}

// PushingAll keeps those of ids who get a push for every message of the
// conversation now: who may hear of it (Reachable), whose push level for
// it is all (Settings.PushLevelIn), who did not mute it and are not in do
// not disturb. It checks no caller.
func (s *Service) PushingAll(ctx context.Context, channelID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	ids, err := s.conversations.Reachable(ctx, channelID, ids)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	settings, err := s.store.SettingsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	overrides, err := s.store.ChannelSettingsOf(ctx, channelID, ids)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var out []uuid.UUID
	for _, id := range ids {
		st, c := SettingsFor(settings, id), overrides[id]
		if !c.Muted && st.PushLevelIn(c) == LevelAll && st.QuietAt(now, st.Location()) == "" {
			out = append(out, id)
		}
	}
	return out, nil
}

// Hold is why a push does not go; empty when it goes. A dropped push is
// logged with it, never with what it is about.
type Hold string

// The reasons notify holds a push back: the conversation is muted, do not
// disturb silenced it, or the person's push level leaves it out.
const (
	HoldMuted Hold = "muted"
	HoldDND   Hold = "dnd"
	HoldLevel Hold = "level"
)

// PushHeld reports why a notification does not go to its recipient's
// browsers by web push now, empty when it goes: not when mute or do not
// disturb silenced it, do not disturb was on when it arrived, the person
// muted the conversation or is in do not disturb by now, and only where
// their push level for the conversation is not nothing, which may differ
// from the level that silenced it on the desktop. A push that waited
// (delivery's push delay) is judged again when it goes. Mute and the
// level hold back nothing the person asked for (Asked); do not disturb
// does.
// It checks no caller.
func (s *Service) PushHeld(ctx context.Context, n Notification) (Hold, error) {
	switch n.Silenced {
	case SilencedByMute:
		return HoldMuted, nil
	case SilencedByDND:
		return HoldDND, nil
	}
	settings, err := s.SettingsOf(ctx, []uuid.UUID{n.RecipientID})
	if err != nil {
		return "", err
	}
	var c ChannelSettings
	if n.ChannelID != (uuid.UUID{}) {
		overrides, err := s.store.ChannelSettingsOf(ctx, n.ChannelID, []uuid.UUID{n.RecipientID})
		if err != nil {
			return "", err
		}
		c = overrides[n.RecipientID]
	}
	return heldBy(settings[n.RecipientID], c, n, s.now()), nil
}

// heldBy is PushHeld's judgement on the person's settings at now. A level
// of nothing on the desktop is decided before do not disturb
// (fanout.silence), so the notification may say level while the person
// was in do not disturb when it arrived: no push then either. A direct
// message or a thread reply has no notification to record that, so the
// time it became news (CreatedAt) decides: one that waited for the push
// delay goes not, though do not disturb ended meanwhile. Reactions push only
// where the person chose so (ReactionsPush), whatever their push level.
func heldBy(st Settings, c ChannelSettings, n Notification, now time.Time) Hold {
	switch {
	case c.Muted && !n.Asked:
		return HoldMuted
	case st.QuietAt(now, st.Location()) != "",
		(n.Silenced == SilencedByLevel || !n.Source.Kept()) && st.QuietAt(n.CreatedAt, st.Location()) != "":
		return HoldDND
	case n.Source == SourceReaction:
		if st.Reactions != ReactionsPush {
			return HoldLevel
		}
	case st.PushLevelIn(c) == LevelNothing && !n.Asked:
		return HoldLevel
	}
	return ""
}
