// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package presence_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

func TestAStatusIsSetShownToEveryoneAndEnds(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, _ := h.Member()
	until := h.Now.Add(time.Hour)
	st, err := h.service.SetStatus(ada, presence.NewStatus{Emoji: " 🏖️ ", Text: " On holiday ", Until: &until})
	if err != nil || st.Emoji != "🏖️" || st.Text != "On holiday" || st.UserID != adaID {
		t.Fatalf("set = %+v, %v", st, err)
	}
	// To the modules alone: the relay sends her state to who shows her.
	if got := chattest.Topics(h.Store.Events()); !slices.Equal(got, []string{"status.changed " + identity.ServerTopic}) {
		t.Errorf("events %v", got)
	}
	statusOf := func() *presence.Status {
		t.Helper()
		list, err := h.service.ListPresence(bob, []uuid.UUID{adaID})
		if err != nil || len(list) != 1 {
			t.Fatalf("bob sees %+v, %v", list, err)
		}
		return list[0].Status
	}
	if st := statusOf(); st == nil || st.Text != "On holiday" {
		t.Fatalf("bob, who shares nothing with ada, sees her status %+v", st)
	}
	h.Now = until
	if st := statusOf(); st != nil {
		t.Errorf("an ended status is still shown: %+v", st)
	}
	if _, err := h.service.SetStatus(ada, presence.NewStatus{Text: "Focus"}); err != nil {
		t.Fatal(err)
	}
	// One change per five seconds: each is a state every watcher hears.
	if err := h.service.ClearStatus(ada); !errors.Is(err, chat.ErrTooSoon) {
		t.Errorf("a second change at once: %v, want ErrTooSoon", err)
	}
	h.Now = h.Now.Add(5 * time.Second)
	if err := h.service.ClearStatus(ada); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(); st != nil {
		t.Errorf("a cleared status is still shown: %+v", st)
	}
}

func TestAStatusIsAnEmojiOrAShortLine(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	past := h.Now.Add(-time.Minute)
	for name, in := range map[string]presence.NewStatus{
		"empty":       {Emoji: " ", Text: ""},
		"words":       {Emoji: "ok", Text: "x"},
		"long emoji":  {Emoji: strings.Repeat("🙂", 9)},
		"long text":   {Text: strings.Repeat("a", 101)},
		"two lines":   {Text: "a\nb"},
		"two emoji":   {Emoji: "🎉🔥"},
		"a symbol":    {Emoji: "€"},
		"bidi text":   {Text: "ok \u202egnp.exe"},
		"hidden text": {Text: "a\u200bb"},
		"bidi emoji":  {Emoji: "\u2066🙂"},
		"in the past": {Text: "late", Until: &past},
	} {
		if _, err := h.service.SetStatus(ada, in); !errors.Is(err, chat.ErrInvalidInput) {
			t.Errorf("%s: %v, want ErrInvalidInput", name, err)
		}
	}
	// The joiner and the tags build one emoji of several; they stay.
	for _, emoji := range []string{"👩\u200d💻", "1️⃣", "🏴\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f"} {
		h.Now = h.Now.Add(5 * time.Second)
		if st, err := h.service.SetStatus(ada, presence.NewStatus{Emoji: emoji}); err != nil || st.Emoji != emoji {
			t.Errorf("%q: %+v, %v", emoji, st, err)
		}
	}
}

// An import sets a status only for a person without one, and leaves out
// one that has ended.
func TestAnImportSetsAStatusOnlyWhereThereIsNone(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	past, later := h.Now.Add(-time.Minute), h.Now.Add(time.Hour)
	if _, err := h.service.ImportStatus(t.Context(), bobID, presence.NewStatus{Text: "Gone", Until: &past}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.service.SetStatus(ada, presence.NewStatus{Text: "Mine"}); err != nil {
		t.Fatal(err)
	}
	h.Store.Events()
	for _, id := range []uuid.UUID{adaID, bobID} {
		set, err := h.service.ImportStatus(t.Context(), id, presence.NewStatus{Emoji: "📅", Text: "In a meeting", Until: &later})
		if err != nil || set != (id == bobID) {
			t.Fatalf("import for %s: %v %v", id, set, err)
		}
	}
	list, err := h.service.ListPresence(bob, []uuid.UUID{adaID, bobID})
	if err != nil {
		t.Fatal(err)
	}
	texts := map[uuid.UUID]string{}
	for _, v := range list {
		if v.Status != nil {
			texts[v.UserID] = v.Status.Text
		}
	}
	if texts[adaID] != "Mine" || texts[bobID] != "In a meeting" || len(texts) != 2 {
		t.Errorf("statuses %v", texts)
	}
	if got := h.Store.Events(); len(got) != 0 {
		t.Errorf("the import told %v", got)
	}
	if err := h.service.StatusesImported(t.Context(), []uuid.UUID{bobID}); err != nil {
		t.Fatal(err)
	}
	if got := h.Store.Events(); len(got) != 1 || got[0].Type != chat.StatusChanged || got[0].UserID != bobID || got[0].Topic != identity.ServerTopic {
		t.Errorf("the import told %v, want bob's status changed", got)
	}
}

// A status set before it took one emoji only may hold more: its text and
// time still change while the emoji stays as it is.
func TestAnEarlierStatusKeepsItsEmoji(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	if err := h.Store.SetStatus(t.Context(), presence.Status{UserID: adaID, Emoji: "🎉🔥", Text: "Launch"}); err != nil {
		t.Fatal(err)
	}
	st, err := h.service.SetStatus(ada, presence.NewStatus{Emoji: "🎉🔥", Text: "Launched"})
	if err != nil || st.Emoji != "🎉🔥" || st.Text != "Launched" {
		t.Errorf("the text changed: %+v, %v", st, err)
	}
	if _, err := h.service.SetStatus(ada, presence.NewStatus{Emoji: "🔥🎉"}); !errors.Is(err, chat.ErrInvalidInput) {
		t.Errorf("two other emoji: %v, want ErrInvalidInput", err)
	}
}
