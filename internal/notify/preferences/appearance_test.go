// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package preferences_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
)

// Appearing offline is the caller's setting: their tabs and presence learn
// of it, nobody's availability names it.
func TestAPersonAppearsOfflineAndBackAgain(t *testing.T) {
	var told []uuid.UUID
	h := notifytest.NewHarness(t, notify.WithPresenceNews(func(id uuid.UUID) { told = append(told, id) }))
	ada, adaID := h.Person()
	_, bobID := h.Person()

	p, err := h.Preferences.SetAppearOffline(ada, true)
	if err != nil || !p.AppearOffline {
		t.Fatalf("hide: %+v, %v", p, err)
	}
	events := h.Store.Events()
	if len(events) != 1 || events[0].Type != notify.SettingsChanged || events[0].Topic != notify.UserTopic(adaID) {
		t.Errorf("events %+v: only ada's own tabs", events)
	}
	if hidden, err := h.Preferences.AppearingOffline(t.Context(), []uuid.UUID{adaID, bobID}); err != nil || !slices.Equal(hidden, []uuid.UUID{adaID}) {
		t.Errorf("appearing offline %v, %v", hidden, err)
	}
	if p, err := h.Preferences.SetAppearOffline(ada, false); err != nil || p.AppearOffline {
		t.Errorf("show: %+v, %v", p, err)
	}
	if hidden, _ := h.Preferences.AppearingOffline(t.Context(), []uuid.UUID{adaID}); len(hidden) != 0 {
		t.Errorf("still hidden %v", hidden)
	}
	if !slices.Equal(told, []uuid.UUID{adaID, adaID}) {
		t.Errorf("presence told %v", told)
	}
}
