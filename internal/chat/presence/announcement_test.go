// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package presence_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// A reader of an announcement channel types where it may write: in a
// thread while readers reply, never in the channel.
func TestReadersTypeOnlyWhereTheyWrite(t *testing.T) {
	h := newHarness(t)
	owner, reader, c := h.Announced(chat.DefaultPosting())
	news := h.Post(owner, c.ID, "We ship on Monday.")
	if err := h.service.Typing(reader, c.ID, uuid.UUID{}); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("in the channel: %v", err)
	}
	if err := h.service.Typing(reader, c.ID, news.ID); err != nil {
		t.Errorf("in a thread: %v", err)
	}
}
