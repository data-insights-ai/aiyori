// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify_test

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// An entry shows each emoji once in the order first given, and each
// reactor once, the latest first.
func TestAnEntrySummarizesItsReactions(t *testing.T) {
	ada, bob, cyd := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	got := notify.Summarize([]notify.Reaction{
		{UserID: bob, Emoji: "👍", At: at}, {UserID: cyd, Emoji: "🎉", At: at.Add(time.Minute)},
		{UserID: bob, Emoji: "🎉", At: at.Add(2 * time.Minute)}, {UserID: ada, Emoji: "👍", At: at.Add(3 * time.Minute)},
	})
	if !slices.Equal(got.Emoji, []string{"👍", "🎉"}) || !slices.Equal(got.People, []uuid.UUID{ada, bob, cyd}) {
		t.Errorf("summary = %+v", got)
	}
	newest := notify.Newest([]notify.Reaction{{UserID: bob, At: at}, {UserID: cyd, At: at.Add(time.Minute)}})
	if newest.UserID != cyd {
		t.Errorf("newest = %+v, want cyd's", newest)
	}
}

// Reactions push only where the person chose Activity and push.
func TestReactionsPushOnlyWhenChosen(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	n := notify.Notification{RecipientID: adaID, Source: notify.SourceReaction, ChannelID: h.Channel(adaID), MessageID: uuid.NewV7(), CreatedAt: h.Now}
	hold, err := h.Service.PushHeld(t.Context(), n)
	if err != nil || hold != notify.HoldLevel {
		t.Errorf("by default: %q, %v; want held", hold, err)
	}
	h.Update(ada, preferences.SettingsChange{Level: notify.LevelNothing, PushLevel: notify.LevelNothing, TimeZone: "UTC", Reactions: new(notify.ReactionsPush)})
	hold, err = h.Service.PushHeld(t.Context(), n)
	if err != nil || hold != "" {
		t.Errorf("chosen, whatever the push level: %q, %v; want it to go", hold, err)
	}
}
