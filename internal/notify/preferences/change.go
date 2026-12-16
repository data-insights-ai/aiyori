// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package preferences

import (
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// SettingsChange replaces a person's level, push level (empty to follow
// the level), desktop sound, keywords, time zone and schedule, and how
// they hear of reactions when that is given.
type SettingsChange struct {
	Level     notify.Level
	PushLevel notify.Level
	Sound     bool
	Keywords  []string
	TimeZone  string
	Schedule  notify.Schedule
	// Reactions and AssistantReactions change when set.
	Reactions          *notify.Reactions
	AssistantReactions *bool
}

// check validates the change and returns it with its keywords trimmed,
// lowered and without repeats.
func (c SettingsChange) check() (SettingsChange, error) {
	if !c.Level.Valid() || c.PushLevel != "" && !c.PushLevel.Valid() {
		return c, fmt.Errorf("%w: level, pushLevel: all, mentions or nothing", notify.ErrInvalidInput)
	}
	if c.Reactions != nil && !c.Reactions.Valid() {
		return c, fmt.Errorf("%w: reactions: off, activity or push", notify.ErrInvalidInput)
	}
	keywords, err := normalizeKeywords(c.Keywords)
	if err != nil {
		return c, err
	}
	c.Keywords = keywords
	if _, err := time.LoadLocation(c.TimeZone); err != nil || c.TimeZone == "" || len(c.TimeZone) > maxTimeZone || c.TimeZone == "Local" {
		return c, fmt.Errorf("%w: timeZone: an IANA time zone such as Europe/Vienna", notify.ErrInvalidInput)
	}
	return c, c.Schedule.Check()
}

func normalizeKeywords(raw []string) ([]string, error) {
	out := make([]string, 0, len(raw))
	for _, k := range raw {
		if utf8.RuneCountInString(k) > maxKeywordSize || !utf8.ValidString(k) {
			return nil, fmt.Errorf("%w: keywords: at most %d characters each", notify.ErrInvalidInput, maxKeywordSize)
		}
		// Matching compares words, so a keyword is kept as its words.
		if k = KeywordForm(k); k == "" {
			return nil, fmt.Errorf("%w: keywords: each needs a letter or digit", notify.ErrInvalidInput)
		}
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	if len(out) > MaxKeywords {
		return nil, fmt.Errorf("%w: keywords: at most %d", notify.ErrInvalidInput, MaxKeywords)
	}
	return out, nil
}

// Limits of the settings, as in the API; MaxKeywords bounds a person's keywords.
const (
	MaxKeywords    = 20
	maxKeywordSize = 40
	maxTimeZone    = 64
)

// maxDND bounds do not disturb turned on by hand.
const maxDND = 366 * 24 * time.Hour

// sameAvailability reports whether a and b decide alike whether the
// person is to be disturbed: do not disturb by hand, the schedule and the
// zone it is read in.
func sameAvailability(a, b notify.Settings) bool {
	sameDay := func(x, y *notify.Hours) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	return a.DNDUntil.Equal(b.DNDUntil) && a.TimeZone == b.TimeZone && a.Schedule.Enabled == b.Schedule.Enabled &&
		slices.EqualFunc(a.Schedule.Days[:], b.Schedule.Days[:], sameDay)
}
