// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reactions_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// A member removed after a reaction checked membership, and before it is
// stored, adds no reaction (chat.StillMember).
func TestAMemberRemovedDuringAReactionAddsNone(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "room", chat.KindPrivate)
	if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	m := h.Post(ada, c.ID, "hello")
	h.RemoveOnWrite(c.ID, bobID)
	if err := h.service.React(bob, m.ID, "👍"); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("react after the removal: %v", err)
	}
	if got, _ := h.service.Message(ada, m.ID); len(got.Reactions) != 0 {
		t.Errorf("reactions %+v", got.Reactions)
	}
}
