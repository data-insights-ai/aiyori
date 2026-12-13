// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
)

// A person's data holds their channels with their role, their status, what
// they saved and pinned and the files they uploaded, nobody else's.
func TestAPersonsChatDataIsTheirsAlone(t *testing.T) {
	h := newHarness(t)
	ada, adaID := h.Member()
	bob, _ := h.Member()
	general := h.Channel(ada, "general", chat.KindPublic)
	if _, err := h.Channels.Join(bob, general.ID); err != nil {
		t.Fatal(err)
	}
	m := h.Post(bob, general.ID, "worth keeping")
	if _, err := h.presences.SetStatus(ada, presence.NewStatus{Emoji: "🌴", Text: "away"}); err != nil {
		t.Fatal(err)
	}
	if err := h.marks.Save(ada, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.marks.Pin(ada, m.ID); err != nil {
		t.Fatal(err)
	}
	h.Upload(ada, general.ID, "notes.txt", "hello")
	h.Upload(bob, general.ID, "other.txt", "not ada's")

	d, err := h.service.PersonalDataOf(t.Context(), adaID)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Memberships) != 1 || d.Memberships[0].Role != chat.RoleOwner || d.Status == nil || d.Status.Text != "away" {
		t.Errorf("memberships and status: %+v %+v", d.Memberships, d.Status)
	}
	if len(d.Saved) != 1 || d.Saved[0].MessageID != m.ID || len(d.Pins) != 1 || d.Pins[0].ChannelID != general.ID {
		t.Errorf("saved and pins: %+v %+v", d.Saved, d.Pins)
	}
	if len(d.Files) != 1 || d.Files[0].Name != "notes.txt" {
		t.Errorf("files: %+v", d.Files)
	}
}
