// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package preferences_test

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

func TestSettingsAreCheckedAndTellOthers(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	bad := []preferences.SettingsChange{
		{Level: "loud", TimeZone: "UTC"},
		{Level: notify.LevelAll, TimeZone: "Mars/Olympus"},
		{Level: notify.LevelAll, TimeZone: "UTC", Keywords: []string{" "}},
		{Level: notify.LevelAll, TimeZone: "UTC", Schedule: notify.Schedule{Days: [7]*notify.Hours{{Start: 600, End: 540}}}},
	}
	for _, c := range bad {
		if _, err := h.Preferences.UpdateSettings(ada, c); !errors.Is(err, notify.ErrInvalidInput) {
			t.Errorf("UpdateSettings(%+v) = %v, want invalid input", c, err)
		}
	}
	p, err := h.Preferences.UpdateSettings(ada, preferences.SettingsChange{Level: notify.LevelAll, TimeZone: "Europe/Vienna", Keywords: []string{"Deploy"}})
	if err != nil || p.Level != notify.LevelAll || !slices.Equal(p.Keywords, []string{"deploy"}) {
		t.Fatalf("UpdateSettings = %+v, %v", p, err)
	}
	events := h.Store.Events()
	if len(events) != 2 || events[0].Topic != notify.UserTopic(adaID) || events[1].Topic != identity.ServerTopic || events[1].UserID != adaID {
		t.Errorf("events = %+v, want settings to ada and availability to everyone", events)
	}
	// Keywords and level decide nothing others see: no availability event.
	_, err = h.Preferences.UpdateSettings(ada, preferences.SettingsChange{Level: notify.LevelMentions, TimeZone: "Europe/Vienna", Keywords: []string{"ship"}})
	if err != nil {
		t.Fatal(err)
	}
	if events := h.Store.Events(); len(events) != 1 || events[0].Topic != notify.UserTopic(adaID) {
		t.Errorf("events = %+v, want only the settings event to ada", events)
	}
}

func TestDoNotDisturbShowsToOthers(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	bob, bobID := h.Person()
	for _, until := range []time.Time{h.Now, h.Now.Add(400 * 24 * time.Hour)} {
		if _, err := h.Preferences.SetDND(ada, until); !errors.Is(err, notify.ErrInvalidInput) {
			t.Errorf("SetDND(%v) = %v, want invalid input", until, err)
		}
	}
	until := h.Now.Add(time.Hour)
	if p, err := h.Preferences.SetDND(ada, until); err != nil || !p.DND.Active || !p.DND.ChangesAt.Equal(until) {
		t.Fatalf("SetDND = %+v, %v", p.DND, err)
	}
	got, err := h.Availability.Availability(bob, []uuid.UUID{adaID, bobID})
	if err != nil || len(got) != 2 || !got[0].DoNotDisturb || got[1].DoNotDisturb {
		t.Fatalf("Availability = %+v, %v; want ada away, bob not", got, err)
	}
	guest := identity.WithPrincipal(t.Context(), identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleGuest})
	got, err = h.Availability.Availability(guest, []uuid.UUID{adaID})
	if err != nil || len(got) != 1 || got[0].DoNotDisturb {
		t.Errorf("a guest reads %+v, %v; want nobody away", got, err)
	}
	if p, err := h.Preferences.EndDND(ada); err != nil || p.DND.Active {
		t.Errorf("EndDND = %+v, %v", p.DND, err)
	}
	if _, err := h.Availability.Availability(bob, nil); !errors.Is(err, notify.ErrInvalidInput) {
		t.Errorf("Availability of nobody = %v, want invalid input", err)
	}
}

func TestAChannelOverrideNeedsAConversationOneReads(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	c := h.Channel(adaID)
	if _, err := h.Preferences.SetChannel(ada, notify.ChannelSettings{ChannelID: uuid.NewV7(), Muted: true}); !errors.Is(err, notify.ErrNotFound) {
		t.Errorf("override for a foreign conversation = %v, want not found", err)
	}
	if _, err := h.Preferences.SetChannel(ada, notify.ChannelSettings{ChannelID: c, Level: "loud"}); !errors.Is(err, notify.ErrInvalidInput) {
		t.Errorf("override with a bad level = %v, want invalid input", err)
	}
	if _, err := h.Preferences.SetChannel(ada, notify.ChannelSettings{ChannelID: c, Level: notify.LevelAll}); err != nil {
		t.Fatal(err)
	}
	p, _ := h.Preferences.Preferences(ada)
	if len(p.Channels) != 1 || p.Channels[0].Level != notify.LevelAll {
		t.Errorf("channels = %+v, want the override", p.Channels)
	}
	if _, err := h.Preferences.SetChannel(ada, notify.ChannelSettings{ChannelID: c}); err != nil {
		t.Fatal(err)
	}
	if p, _ := h.Preferences.Preferences(ada); len(p.Channels) != 0 {
		t.Errorf("channels after reset = %+v, want none", p.Channels)
	}
}
