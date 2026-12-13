// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package availability_test

import (
	"testing"
	"time"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// Notification hours that start and a pause that runs out are told to
// everyone once, when the call after them runs; a quiet minute tells
// nothing.
func TestAvailabilityChangesAreAnnounced(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	bob, bobID := h.Person()
	h.Now = time.Date(2026, 11, 30, 7, 59, 0, 0, time.UTC) // a Monday, 08:59 in Vienna
	h.Update(ada, preferences.SettingsChange{Level: notify.LevelMentions, TimeZone: "Europe/Vienna", Schedule: notifytest.Workdays(9*60, 17*60)})
	if _, err := h.Preferences.SetDND(bob, h.Now.Add(30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	h.Store.Events()
	announce := func(since time.Time) []notify.Event {
		t.Helper()
		next, err := h.Availability.AnnounceAvailability(t.Context(), since)
		if err != nil || !next.Equal(h.Now) {
			t.Fatalf("AnnounceAvailability = %v, %v", next, err)
		}
		return h.Store.Events()
	}
	start := h.Now
	h.Now = h.Now.Add(2 * time.Minute) // ada's hours began at 09:00
	if got := announce(start); len(got) != 1 || got[0].UserID != adaID || got[0].Topic != identity.ServerTopic {
		t.Errorf("at nine: %+v, want ada's availability to everyone", got)
	}
	if got := announce(h.Now.Add(-time.Minute)); len(got) != 0 {
		t.Errorf("a quiet minute: %+v", got)
	}
	start = h.Now
	h.Now = h.Now.Add(30 * time.Minute) // bob's pause ran out
	if got := announce(start); len(got) != 1 || got[0].UserID != bobID {
		t.Errorf("when the pause ends: %+v, want bob's", got)
	}
}
