// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package messages_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// A removal that commits after a post or an edit checked membership, and
// before it writes, refuses the write: a removed member writes nothing
// after the removal, as accessTo would answer them now (ErrForbidden in a
// public channel they still read, ErrNotFound in a private one).
func TestAMemberRemovedDuringAWriteWritesNothing(t *testing.T) {
	for _, tc := range []struct {
		kind chat.Kind
		want error
	}{{chat.KindPublic, chat.ErrForbidden}, {chat.KindPrivate, chat.ErrNotFound}} {
		h := chattest.NewStack(t)
		ada, _ := h.Member()
		bob, bobID := h.Member()
		c := h.Channel(ada, "room", tc.kind)
		if _, err := h.Channels.AddMember(ada, c.ID, bobID); err != nil {
			t.Fatal(err)
		}
		own := h.Post(bob, c.ID, "mine")

		h.RemoveOnWrite(c.ID, bobID)
		if _, err := h.Messages.Post(bob, c.ID, chat.NewMessage{Markdown: "after"}); !errors.Is(err, tc.want) {
			t.Errorf("%s: post after the removal: %v, want %v", tc.kind, err, tc.want)
		}
		text := "edited after"
		if _, err := h.Messages.Edit(bob, own.ID, &text); !errors.Is(err, tc.want) {
			t.Errorf("%s: edit after the removal: %v, want %v", tc.kind, err, tc.want)
		}
		page, err := h.History.Messages(ada, c.ID, uuid.UUID{}, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range page.Items {
			if m.Markdown == "after" || m.Markdown == text {
				t.Errorf("%s: a removed member wrote %q", tc.kind, m.Markdown)
			}
		}
	}
}
