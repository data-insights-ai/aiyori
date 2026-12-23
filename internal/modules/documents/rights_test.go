// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package documents_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/documentstest"
)

// Who reads a conversation and may not post in it reads its documents and
// changes none.
func TestWhoMayNotPostOnlyReads(t *testing.T) {
	for name, setting := range map[string]func(h *documentstest.Harness) (writer, reader context.Context, channel uuid.UUID, then func()){
		"no member of a public channel": func(h *documentstest.Harness) (context.Context, context.Context, uuid.UUID, func()) {
			ada, _ := h.Member()
			eve, _ := h.Member()
			return ada, eve, h.Channel(ada, "open", chat.KindPublic).ID, nil
		},
		"a reader of an announcement channel": func(h *documentstest.Harness) (context.Context, context.Context, uuid.UUID, func()) {
			owner, reader, c := h.Announced(chat.Posting{ReaderReactions: true, ReaderReplies: true})
			return owner, reader, c.ID, nil
		},
		"a member of an archived channel": func(h *documentstest.Harness) (context.Context, context.Context, uuid.UUID, func()) {
			ada, _ := h.Member()
			c := h.Channel(ada, "done", chat.KindPrivate).ID
			return ada, ada, c, func() {
				if _, err := h.Channels.UpdateChannel(ada, c, channels.ChannelChange{Archived: new(true)}); err != nil {
					t.Fatal(err)
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := documentstest.NewHarness(t)
			writer, reader, channel, then := setting(h)
			d := h.Document(writer, channel, "Plan")
			h.Send(writer, d.ID, documentstest.Typing(0, "x"))
			if then != nil {
				then()
			}
			readsOnly(t, h, reader, channel, d.ID)
		})
	}
}

func readsOnly(t *testing.T, h *documentstest.Harness, reader context.Context, channel, id uuid.UUID) {
	t.Helper()
	got, err := h.Service.Get(reader, id)
	if err != nil || got.Version != 1 {
		t.Errorf("get: %+v %v", got.Document, err)
	}
	for what, call := range map[string]func() error{
		"create": func() error { _, err := h.Service.Create(reader, channel, "Mine"); return err },
		"send":   func() error { _, err := h.Service.Send(reader, id, documentstest.Typing(1, "y")); return err },
		"rename": func() error { _, err := h.Service.Rename(reader, id, "Mine"); return err },
		"caret":  func() error { return h.Service.Show(reader, id, documents.Caret{Version: 1}) },
	} {
		err := call()
		if !errors.Is(err, chat.ErrForbidden) && !errors.Is(err, chat.ErrArchived) {
			t.Errorf("%s: %v", what, err)
		}
	}
	after, err := h.Service.Get(reader, id)
	if err != nil || after.Version != 1 || after.Title != "Plan" {
		t.Errorf("afterwards: %+v %v", after.Document, err)
	}
}

// A guest writes where they are a member and finds nothing elsewhere, a
// public channel included.
func TestAGuestWritesOnlyWhereTheyAreAMember(t *testing.T) {
	h := documentstest.NewHarness(t)
	ada, _ := h.Person(identity.RoleAdmin) // only an admin adds a guest
	guest, guestID := h.Person(identity.RoleGuest)
	with, without := h.Channel(ada, "with", chat.KindPrivate).ID, h.Channel(ada, "open", chat.KindPublic).ID
	h.Joined(ada, with, guestID)
	h.Send(guest, h.Document(ada, with, "Plan").ID, documentstest.Typing(0, "x"))
	hidden := h.Document(ada, without, "Hidden").ID
	if _, err := h.Service.Get(guest, hidden); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("a public channel's: %v", err)
	}
	if _, err := h.Service.Send(guest, hidden, documentstest.Typing(0, "x")); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("writing there: %v", err)
	}
}
