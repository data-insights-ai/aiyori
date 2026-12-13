// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package preferences_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// An import fills only the notification settings still at their
// defaults, and an override only for a conversation without one.
func TestAnImportFillsOnlyDefaultNotificationSettings(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	if err := h.Preferences.ImportSettings(t.Context(), adaID, notify.LevelAll, []string{"Deploy", "ada", "", "deploy"}); err != nil {
		t.Fatal(err)
	}
	p, err := h.Preferences.Preferences(ada)
	if err != nil || p.Level != notify.LevelAll || !slices.Equal(p.Keywords, []string{"deploy", "ada"}) {
		t.Fatalf("imported settings: %+v %v", p.Settings, err)
	}
	_, err = h.Preferences.UpdateSettings(ada, preferences.SettingsChange{Level: notify.LevelNothing, TimeZone: "UTC", Keywords: []string{"mine"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Preferences.ImportSettings(t.Context(), adaID, notify.LevelAll, []string{"deploy"}); err != nil {
		t.Fatal(err)
	}
	if p, _ := h.Preferences.Preferences(ada); p.Level != notify.LevelNothing || !slices.Equal(p.Keywords, []string{"mine"}) {
		t.Errorf("an import again undid the person's settings: %+v", p.Settings)
	}
	town, mine := uuid.NewV7(), uuid.NewV7()
	if err := h.Store.SaveChannelSettings(t.Context(), adaID, notify.ChannelSettings{ChannelID: mine, Level: notify.LevelAll}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []notify.ChannelSettings{{ChannelID: town, Muted: true}, {ChannelID: mine, Muted: true}} {
		if err := h.Preferences.ImportChannel(t.Context(), adaID, c); err != nil {
			t.Fatal(err)
		}
	}
	p, _ = h.Preferences.Preferences(ada)
	want := []notify.ChannelSettings{{ChannelID: town, Muted: true}, {ChannelID: mine, Level: notify.LevelAll}}
	for _, w := range want {
		if !slices.Contains(p.Channels, w) {
			t.Errorf("channels %+v, want %+v among them", p.Channels, w)
		}
	}
}
