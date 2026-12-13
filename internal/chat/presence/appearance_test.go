// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package presence_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
)

// hiding is a presence.Appearance with a set of people who appear offline.
type hiding map[uuid.UUID]bool

func (h hiding) AppearingOffline(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !h[id] }), nil
}

// Someone who appears offline is offline to everyone else while connected
// and active, tells nobody of it, and is no one <@here> reaches; they see
// themselves as they are, and switching sends their state once.
func TestWhoAppearsOfflineIsOfflineToEveryoneElse(t *testing.T) {
	hidden := hiding{}
	h := newHarness(t, presence.WithAppearance(hidden))
	ada, adaID := h.Member()
	bob, bobID := h.Member()
	if _, err := h.Channels.OpenDirect(ada, []uuid.UUID{bobID}); err != nil {
		t.Fatal(err)
	}
	h.Live.Events()
	hidden[bobID] = true

	conn := presence.Connection{UserID: bobID, ID: "tab-1"}
	h.connected(conn)
	h.active(bob)
	if got := h.flushed(); len(got) != 0 {
		t.Errorf("a hidden connection told %v", got)
	}
	if seen := h.seen(ada, bobID); seen[bobID] != presence.Offline {
		t.Errorf("ada sees bob %s", seen[bobID])
	}
	if seen := h.seen(bob, bobID); seen[bobID] != presence.Online {
		t.Errorf("bob sees himself %s", seen[bobID])
	}
	if online, _, err := h.service.Online(t.Context(), []uuid.UUID{adaID, bobID}); err != nil || slices.Contains(online, bobID) {
		t.Errorf("@here reaches %v, %v", online, err)
	}

	// Showing himself again sends his state with the next flush.
	delete(hidden, bobID)
	h.service.AppearanceChanged(bobID)
	if got, want := h.flushed(), []uuid.UUID{bobID}; !slices.Equal(got, want) {
		t.Errorf("showing told %v, want %v", got, want)
	}
	if seen := h.seen(ada, bobID); seen[bobID] != presence.Online {
		t.Errorf("ada sees bob %s once shown", seen[bobID])
	}
}

// Typing would show someone who appears offline as active: they type
// unseen, and the call succeeds as for anyone else.
func TestWhoAppearsOfflineTypesUnseen(t *testing.T) {
	hidden := hiding{}
	h := newHarness(t, presence.WithAppearance(hidden))
	ada, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.Channels.Join(bob, c.ID); err != nil {
		t.Fatal(err)
	}
	h.Live.Events()
	hidden[bobID] = true

	if err := h.service.Typing(bob, c.ID, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	if got := h.Live.Events(); len(got) != 0 {
		t.Errorf("hidden typing published %+v", got)
	}
}
