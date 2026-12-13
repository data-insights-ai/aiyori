// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package organizing_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// A pin speaks to the whole channel: in an announcement channel only its
// owners, admins and posters pin and unpin.
func TestReadersPinNothingInAnAnnouncementChannel(t *testing.T) {
	h := newHarness(t)
	owner, reader, c := h.Announced(chat.DefaultPosting())
	news := h.Post(owner, c.ID, "We ship on Monday.")
	if err := h.service.Pin(reader, news.ID); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("a reader pins: %v", err)
	}
	if err := h.service.Pin(owner, news.ID); err != nil {
		t.Errorf("the owner pins: %v", err)
	}
	if err := h.service.Unpin(reader, news.ID); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("a reader unpins: %v", err)
	}
}
