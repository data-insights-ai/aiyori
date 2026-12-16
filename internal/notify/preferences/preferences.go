// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package preferences

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Preferences are a person's settings, their do not disturb now, their
// overrides per conversation and their choice of push and digest.
type Preferences struct {
	notify.Settings
	DND      notify.Status
	Channels []notify.ChannelSettings
	Delivery notify.DeliveryView
}

// Preferences returns the caller's.
func (s *Service) Preferences(ctx context.Context) (Preferences, error) {
	me, err := notify.Caller(ctx)
	if err != nil {
		return Preferences{}, err
	}
	return s.PreferencesOf(ctx, me)
}

// PreferencesOf returns a person's preferences, for their data export.
// It checks no caller; the asking module does.
func (s *Service) PreferencesOf(ctx context.Context, me uuid.UUID) (Preferences, error) {
	st, err := s.kernel.SettingsOf(ctx, me)
	if err != nil {
		return Preferences{}, err
	}
	channels, err := s.kernel.Store().ChannelSettingsOfUser(ctx, me)
	if err != nil {
		return Preferences{}, err
	}
	view, err := s.kernel.Delivery().Of(ctx, me)
	if err != nil {
		return Preferences{}, err
	}
	return Preferences{Settings: st, DND: st.Status(s.kernel.Now()), Channels: channels, Delivery: view}, nil
}

// UpdateSettings replaces the caller's level, keywords, time zone and
// schedule. A schedule changes what others see, so they refetch too.
func (s *Service) UpdateSettings(ctx context.Context, change SettingsChange) (Preferences, error) {
	change, err := change.check()
	if err != nil {
		return Preferences{}, err
	}
	return s.change(ctx, func(st *notify.Settings) {
		st.Level, st.PushLevel, st.Sound = change.Level, change.PushLevel, change.Sound
		st.Keywords, st.TimeZone, st.Schedule = change.Keywords, change.TimeZone, change.Schedule
		if change.Reactions != nil {
			st.Reactions = *change.Reactions
		}
		if change.AssistantReactions != nil {
			st.AssistantReactions = *change.AssistantReactions
		}
	})
}

// SetDND turns do not disturb on until the given time, at most 366 days
// ahead.
func (s *Service) SetDND(ctx context.Context, until time.Time) (Preferences, error) {
	now := s.kernel.Now()
	if !until.After(now) || until.Sub(now) > maxDND {
		return Preferences{}, fmt.Errorf("%w: until: after now and at most 366 days ahead", notify.ErrInvalidInput)
	}
	return s.change(ctx, func(st *notify.Settings) { st.DNDUntil = until.UTC() })
}

// EndDND ends do not disturb turned on by hand; a schedule stays.
func (s *Service) EndDND(ctx context.Context) (Preferences, error) {
	return s.change(ctx, func(st *notify.Settings) { st.DNDUntil = time.Time{} })
}

// change applies edit to the caller's settings, locked so that two
// changes at once both hold, and tells their tabs; everyone who sees the
// caller's availability only when what decides it changed.
func (s *Service) change(ctx context.Context, edit func(*notify.Settings)) (Preferences, error) {
	me, err := notify.Caller(ctx)
	if err != nil {
		return Preferences{}, err
	}
	err = notify.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		before, err := tx.LockSettings(ctx, me, s.kernel.Now())
		if err != nil {
			return err
		}
		st := before
		edit(&st)
		if err := tx.SaveSettings(ctx, st, s.kernel.Now()); err != nil {
			return err
		}
		// Off ends the entries about reactions there are, as it ends new ones.
		if st.Reactions == notify.ReactionsOff && before.Reactions != notify.ReactionsOff {
			if _, err := tx.DeleteReactionEntries(ctx, me, uuid.UUID{}); err != nil {
				return err
			}
		}
		if err := tx.Emit(ctx, notify.UserEvent(notify.SettingsChanged, me)); err != nil {
			return err
		}
		if sameAvailability(before, st) {
			return nil
		}
		return tx.Emit(ctx, notify.AvailabilityEvent(me))
	})
	if err != nil {
		return Preferences{}, err
	}
	return s.Preferences(ctx)
}

// SetChannel stores the caller's override for a conversation they may
// read: a level of its own (empty to follow theirs) and mute, which ends
// its entries about reactions.
func (s *Service) SetChannel(ctx context.Context, c notify.ChannelSettings) (notify.ChannelSettings, error) {
	me, err := notify.Caller(ctx)
	if err != nil {
		return notify.ChannelSettings{}, err
	}
	if c.Level != "" && !c.Level.Valid() || c.PushLevel != "" && !c.PushLevel.Valid() {
		return notify.ChannelSettings{}, fmt.Errorf("%w: level, pushLevel: all, mentions or nothing", notify.ErrInvalidInput)
	}
	if err := s.kernel.Conversations().Readable(ctx, me, c.ChannelID); err != nil {
		return notify.ChannelSettings{}, err
	}
	err = notify.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.SaveChannelSettings(ctx, me, c); err != nil {
			return err
		}
		// A muted conversation tells nothing of reactions, also not by the
		// entries it had.
		if c.Muted {
			if _, err := tx.DeleteReactionEntries(ctx, me, c.ChannelID); err != nil {
				return err
			}
		}
		return tx.Emit(ctx, notify.UserEvent(notify.SettingsChanged, me))
	})
	return c, err
}
