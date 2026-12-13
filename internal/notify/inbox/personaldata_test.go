// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package inbox_test

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// A person's export lists all their notifications and settings; erasing
// them leaves nothing of theirs and everyone else's as it was.
func TestAPersonsNotificationsAreExportedAndErased(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	bob, bobID := h.Person()
	c := h.Channel(adaID, bobID)
	for range 3 {
		h.Deliver(h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention}))
	}
	h.Deliver(h.Message(c, adaID, notify.Recipient{UserID: bobID, Source: notify.SourceMention}))
	h.Update(ada, preferences.SettingsChange{Level: notify.LevelAll, Keywords: []string{"release"}, TimeZone: "Europe/Vienna"})
	n := 0
	for _, err := range h.Inbox.NotificationsOf(t.Context(), adaID) {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	prefs, err := h.Preferences.PreferencesOf(t.Context(), adaID)
	if n != 3 || err != nil || prefs.Keywords[0] != "release" {
		t.Errorf("export: %d notifications, %+v, %v", n, prefs, err)
	}
	if err := h.Inbox.Erase(t.Context(), adaID); err != nil {
		t.Fatal(err)
	}
	if left := h.List(ada).Items; len(left) != 0 {
		t.Errorf("%d notifications left after erasing", len(left))
	}
	if prefs, _ := h.Preferences.PreferencesOf(t.Context(), adaID); len(prefs.Keywords) != 0 {
		t.Errorf("settings left after erasing: %+v", prefs)
	}
	if len(h.List(bob).Items) != 1 {
		t.Error("someone else's notification went too")
	}
}

// A channel's shorter retention removes only the notifications about it.
func TestPruneChannelRemovesOnlyThatChannelsOldNotifications(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	short, long := h.Channel(adaID, bobID), h.Channel(adaID, bobID)
	h.Deliver(h.Message(short, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention}))
	h.Deliver(h.Message(long, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention}))
	h.Now = h.Now.Add(48 * time.Hour)
	h.Deliver(h.Message(short, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention}))
	removed, err := h.Inbox.PruneChannel(t.Context(), short, h.Now.Add(-24*time.Hour))
	if err != nil || removed != 1 || len(h.List(ada).Items) != 2 {
		t.Errorf("PruneChannel = %d, %v; %d left, want the old one of that channel gone", removed, err, len(h.List(ada).Items))
	}
}
