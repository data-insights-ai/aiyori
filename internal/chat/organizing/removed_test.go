// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package organizing_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// A member removed after a pin or unpin checked membership, and before it
// is stored, changes no pin (chat.StillMember).
func TestAMemberRemovedDuringAPinChangesNone(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(ada, "room", chat.KindPublic)
	if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	pinned, loose := h.Post(ada, c.ID, "pinned"), h.Post(ada, c.ID, "loose")
	if err := h.service.Pin(ada, pinned.ID); err != nil {
		t.Fatal(err)
	}
	h.RemoveOnWrite(c.ID, bobID)
	if err := h.service.Pin(bob, loose.ID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("pin after the removal: %v", err)
	}
	if err := h.service.Unpin(bob, pinned.ID); !errors.Is(err, chat.ErrForbidden) {
		t.Errorf("unpin after the removal: %v", err)
	}
	if pins, err := h.service.Pins(ada, c.ID); err != nil || len(pins) != 1 || pins[0].Message.ID != pinned.ID {
		t.Errorf("pins %+v, %v", pins, err)
	}
}
