// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify

import (
	"cmp"
	"fmt"
	"time"
	_ "time/tzdata" // the server image has no zoneinfo; schedules need every zone
	"uuid"
)

// Level is how much alerts a person, or a conversation for them.
type Level string

// The levels. Notifications are kept at every level; the level decides
// what alerts.
const (
	// LevelAll alerts for every message of a conversation.
	LevelAll Level = "all"
	// LevelMentions alerts for the notifications only: mentions, direct
	// messages, thread replies, keywords, reminders and assistants.
	LevelMentions Level = "mentions"
	// LevelNothing alerts for nothing but what the person asked for, as a
	// reminder (Request.Asked).
	LevelNothing Level = "nothing"
)

// Valid reports whether l is one of the levels.
func (l Level) Valid() bool { return l == LevelAll || l == LevelMentions || l == LevelNothing }

// Limits of the settings, as in the API.
const (
	dayMinutes = 24 * 60
)

// Hours are when notifications alert on one day: minutes after midnight,
// Start before End, End at most 24:00.
type Hours struct {
	Start, End int
}

// Schedule is the person's notification hours per weekday (indexed by
// time.Weekday); nil is a day without any. Outside them, while Enabled,
// do not disturb is on.
type Schedule struct {
	Enabled bool
	Days    [7]*Hours
}

// Settings are one person's notification preferences. DNDUntil is do not
// disturb turned on by hand, zero when off. AppearOffline: they appear
// offline to everyone else, which chat's presence reads. PushLevel and
// Sound are Mattermost's and Slack's push and desktop sound settings.
type Settings struct {
	UserID        uuid.UUID
	Level         Level
	Keywords      []string
	TimeZone      string
	Schedule      Schedule
	DNDUntil      time.Time
	AppearOffline bool
	// PushLevel is the level web push alerts at; empty follows Level.
	PushLevel Level
	// Sound: desktop alerts play the browser's sound.
	Sound bool
	// Reactions is how they hear of reactions to their own messages.
	Reactions Reactions
	// AssistantReactions: an assistant's reaction counts as a person's.
	AssistantReactions bool
}

// DefaultSettings are a person's settings until they change one: alerts
// for what concerns them, no keywords, no schedule.
func DefaultSettings(userID uuid.UUID) Settings {
	return Settings{UserID: userID, Level: LevelMentions, Keywords: []string{}, TimeZone: "UTC", Sound: true, Reactions: ReactionsActivity}
}

// Location is the person's time zone; one that no longer loads reads as UTC.
func (s Settings) Location() *time.Location {
	loc, err := time.LoadLocation(s.TimeZone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// ChannelSettings are one person's overrides for one conversation: a
// level and a push level of its own (empty to follow theirs), mute, and
// whether a mention of everyone (@channel, @here, @all) alerts there.
type ChannelSettings struct {
	ChannelID        uuid.UUID
	Level            Level
	PushLevel        Level
	Muted            bool
	IgnoreBroadcasts bool
}

// None reports whether the overrides change nothing.
func (c ChannelSettings) None() bool {
	return c.Level == "" && c.PushLevel == "" && !c.Muted && !c.IgnoreBroadcasts
}

// PushLevelIn is the level web push alerts at in a conversation with the
// overrides c: its own push level, else the person's, else the level that
// alerts on the desktop there.
func (s Settings) PushLevelIn(c ChannelSettings) Level {
	return cmp.Or(c.PushLevel, s.PushLevel, c.Level, s.Level)
}

// Check returns ErrInvalidInput for a day whose hours do not start before
// they end within the day.
func (s Schedule) Check() error {
	for _, h := range s.Days {
		if h != nil && (h.Start < 0 || h.Start >= h.End || h.End > dayMinutes) {
			return fmt.Errorf("%w: schedule: each day's start before its end", ErrInvalidInput)
		}
	}
	return nil
}
