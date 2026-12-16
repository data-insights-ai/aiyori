// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notifytest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// settingsOf is the defaults of user with level and keywords.
func settingsOf(user uuid.UUID, level notify.Level, keywords ...string) notify.Settings {
	st := notify.DefaultSettings(user)
	st.Level, st.Keywords = level, append([]string{}, keywords...)
	return st
}

func saveSettings(t *testing.T, s Stores, sts ...notify.Settings) {
	t.Helper()
	for _, st := range sts {
		if err := s.SaveSettings(t.Context(), st, now); err != nil {
			t.Fatal(err)
		}
	}
}

// sameSettings compares two settings by value, their times by instant.
func sameSettings(a, b notify.Settings) bool {
	days := func(s notify.Schedule) [7]notify.Hours {
		var out [7]notify.Hours
		for i, h := range s.Days {
			if h != nil {
				out[i] = *h
			}
		}
		return out
	}
	return a.UserID == b.UserID && a.Level == b.Level && slices.Equal(a.Keywords, b.Keywords) && a.TimeZone == b.TimeZone &&
		a.Schedule.Enabled == b.Schedule.Enabled && days(a.Schedule) == days(b.Schedule) && a.DNDUntil.Equal(b.DNDUntil) &&
		a.AppearOffline == b.AppearOffline && a.PushLevel == b.PushLevel && a.Sound == b.Sound && a.Reactions == b.Reactions &&
		a.AssistantReactions == b.AssistantReactions
}

func userIDs(sts []notify.Settings) []uuid.UUID {
	out := make([]uuid.UUID, len(sts))
	for i, st := range sts {
		out[i] = st.UserID
	}
	return slices.SortedFunc(slices.Values(out), uuid.UUID.Compare)
}

func settingsKept(t *testing.T, s Stores) {
	ctx := t.Context()
	first, second, none := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	full := settingsOf(first, notify.LevelAll, "größe")
	full.TimeZone, full.Schedule, full.DNDUntil = "Europe/Vienna", Workdays(540, 1020), now
	full.AppearOffline, full.PushLevel, full.Sound = true, notify.LevelNothing, false
	full.Reactions, full.AssistantReactions = notify.ReactionsPush, true
	saveSettings(t, s, settingsOf(second, notify.LevelMentions, "deploy", "release notes"), settingsOf(none, notify.LevelAll), full)
	got, err := s.SettingsOf(ctx, []uuid.UUID{first, uuid.NewV7()})
	if err != nil || len(got) != 1 || !sameSettings(got[first], full) {
		t.Errorf("as saved, of those with any: %+v, %v", got, err)
	}
	changed := settingsOf(first, notify.LevelNothing)
	saveSettings(t, s, changed)
	if got, _ := s.SettingsOf(ctx, []uuid.UUID{first}); !sameSettings(got[first], changed) {
		t.Errorf("saved over: %+v", got[first])
	}
	saveSettings(t, s, full)
	keywords, err := s.KeywordSettings(ctx)
	if err != nil || len(keywords) != 2 || keywords[0].UserID != first || keywords[1].UserID != second || !sameSettings(keywords[0], full) {
		t.Errorf("the two with keywords, by person, in full: %+v, %v", keywords, err)
	}
	for most, want := range map[int]int{1: 1, 2: 2, 10: 2} {
		if n, err := s.KeywordHolders(ctx, most); err != nil || n != want {
			t.Errorf("keyword holders up to %d: %d, %v", most, n, err)
		}
	}
}

func settingsLocked(t *testing.T, s Stores) {
	ctx := t.Context()
	fresh, saved := uuid.NewV7(), uuid.NewV7()
	if _, err := s.LockSettings(ctx, fresh, now); err == nil {
		t.Error("a lock outside a transaction")
	}
	mine := settingsOf(saved, notify.LevelAll, "deploy")
	saveSettings(t, s, mine)
	err := s.InTx(ctx, func(ctx context.Context, tx notify.Store) error {
		st, err := tx.(Stores).LockSettings(ctx, fresh, now)
		if err != nil || !sameSettings(st, notify.DefaultSettings(fresh)) {
			return errors.Join(err, errors.New("the defaults before the first change"))
		}
		if st, err := tx.(Stores).LockSettings(ctx, saved, now); err != nil || !sameSettings(st, mine) {
			return errors.Join(err, errors.New("the saved settings"))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := s.SettingsOf(ctx, []uuid.UUID{fresh}); !sameSettings(got[fresh], notify.DefaultSettings(fresh)) {
		t.Errorf("the lock stored the defaults: %+v", got)
	}
}

func pushAll(t *testing.T, s Stores) {
	ctx := t.Context()
	channel, elsewhere := uuid.NewV7(), uuid.NewV7()
	byLevel, byPush, pushedDown, byOverride, byOverridePush, overrideDown, overrideElsewhere, both := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(),
		uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	push := settingsOf(byPush, notify.LevelNothing)
	push.PushLevel = notify.LevelAll
	down := settingsOf(pushedDown, notify.LevelAll)
	down.PushLevel = notify.LevelMentions
	saveSettings(t, s, settingsOf(byLevel, notify.LevelAll), push, down, settingsOf(both, notify.LevelAll))
	for user, c := range map[uuid.UUID]notify.ChannelSettings{
		byOverride:        {ChannelID: channel, Level: notify.LevelAll},
		byOverridePush:    {ChannelID: channel, Level: notify.LevelNothing, PushLevel: notify.LevelAll},
		overrideDown:      {ChannelID: channel, Level: notify.LevelAll, PushLevel: notify.LevelNothing},
		overrideElsewhere: {ChannelID: elsewhere, PushLevel: notify.LevelAll},
		both:              {ChannelID: channel, PushLevel: notify.LevelAll},
	} {
		if err := s.SaveChannelSettings(ctx, user, c); err != nil {
			t.Fatal(err)
		}
	}
	want := slices.SortedFunc(slices.Values([]uuid.UUID{byLevel, byPush, byOverride, byOverridePush, both}), uuid.UUID.Compare)
	if got, err := s.PushAllCandidates(ctx, channel); err != nil || !slices.Equal(got, want) {
		t.Errorf("by their own, else the override's, each once, by person: %v, %v; want %v", got, err, want)
	}
	for most, n := range map[int]int{1: 1, len(want): len(want), 100: len(want)} {
		if got, err := s.PushAllCandidateCount(ctx, channel, most); err != nil || got != n {
			t.Errorf("counted up to %d: %d, %v", most, got, err)
		}
	}
	if n, err := s.PushAllCandidateCount(ctx, elsewhere, 100); err != nil || n != 4 {
		t.Errorf("elsewhere, the three by their settings and the override there: %d, %v", n, err)
	}
}

func overrides(t *testing.T, s Stores) {
	ctx := t.Context()
	ada, bob, first, second := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	full := notify.ChannelSettings{ChannelID: first, Level: notify.LevelAll, PushLevel: notify.LevelNothing, Muted: true, IgnoreBroadcasts: true}
	muted := notify.ChannelSettings{ChannelID: second, Muted: true}
	for _, save := range []struct {
		user uuid.UUID
		c    notify.ChannelSettings
	}{{ada, muted}, {ada, full}, {bob, muted}} {
		if err := s.SaveChannelSettings(ctx, save.user, save.c); err != nil {
			t.Fatal(err)
		}
	}
	if list, err := s.ChannelSettingsOfUser(ctx, ada); err != nil || !slices.Equal(list, []notify.ChannelSettings{full, muted}) {
		t.Errorf("ada's, by channel: %+v, %v", list, err)
	}
	if of, err := s.ChannelSettingsOf(ctx, second, []uuid.UUID{ada, bob, uuid.NewV7()}); err != nil || len(of) != 2 || of[ada] != muted || of[bob] != muted {
		t.Errorf("in the second, of those with one: %+v, %v", of, err)
	}
	changed := notify.ChannelSettings{ChannelID: first, Level: notify.LevelNothing}
	if err := s.SaveChannelSettings(ctx, ada, changed); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveChannelSettings(ctx, ada, notify.ChannelSettings{ChannelID: second}); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.ChannelSettingsOfUser(ctx, ada); !slices.Equal(list, []notify.ChannelSettings{changed}) {
		t.Errorf("after a change and a removal: %+v", list)
	}
	if list, err := s.ChannelSettingsOfUser(ctx, uuid.NewV7()); err != nil || len(list) != 0 {
		t.Errorf("of none: %+v, %v", list, err)
	}
}

func turning(t *testing.T, s Stores) {
	since, until := now, now.Add(time.Hour)
	pause := func(at time.Time) notify.Settings {
		st := settingsOf(uuid.NewV7(), notify.LevelMentions)
		st.DNDUntil = at
		return st
	}
	hours := settingsOf(uuid.NewV7(), notify.LevelMentions)
	hours.Schedule = Workdays(540, 1020)
	atSince, between, atUntil, later := pause(since), pause(since.Add(time.Minute)), pause(until), pause(until.Add(time.Minute))
	saveSettings(t, s, hours, atSince, between, atUntil, later, settingsOf(uuid.NewV7(), notify.LevelAll))
	got, err := s.SettingsChangingBetween(t.Context(), since, until)
	want := slices.SortedFunc(slices.Values([]uuid.UUID{hours.UserID, between.UserID, atUntil.UserID}), uuid.UUID.Compare)
	if err != nil || !slices.Equal(userIDs(got), want) {
		t.Errorf("those with hours and whose pause ran out in (since, until]: %v, %v; want %v", userIDs(got), err, want)
	}
}
