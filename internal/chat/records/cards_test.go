// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// A deleted message keeps no cards, unless a hold covers it: the hold
// keeps them with its text. Retention removes a message with its cards.
func TestADeletedMessagesCardsStayOnlyForAHold(t *testing.T) {
	h := newHarness(t)
	ada, _ := h.Member()
	deploys := h.Channel(ada, "deploys", chat.KindPublic)
	notes := h.Channel(ada, "notes", chat.KindPublic)
	card := []rich.Card{{Title: "Build 42", Text: "the secret token"}}
	post := func(channelID uuid.UUID) chat.MessageView {
		m, err := h.Messages.Post(ada, channelID, chat.NewMessage{Cards: card})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	free, held := post(notes.ID), post(deploys.ID)
	h.Holds.Now = chat.Held{{ID: uuid.NewV7(), Channels: []uuid.UUID{deploys.ID}, From: h.Now.Add(-time.Hour)}}
	for _, m := range []chat.MessageView{free, held} {
		if err := h.Messages.Delete(ada, m.ID); err != nil {
			t.Fatal(err)
		}
		if stored, err := h.Store.MessageByID(t.Context(), m.ID); err != nil || stored.Cards != nil {
			t.Errorf("a deleted message keeps its cards: %+v, %v", stored.Cards, err)
		}
	}
	kept := heldExport(t, h, h.Holds.Now[0])
	if len(kept) != 1 || kept[0].ID != held.ID || kept[0].Deletion == nil || len(kept[0].Cards) != 1 || kept[0].Cards[0].Title != "Build 42" {
		t.Fatalf("the hold kept %+v", kept)
	}
	expiring := post(notes.ID)
	h.Now = h.Now.Add(48 * time.Hour)
	if _, err := h.service.ExpireMessages(t.Context(), records.Expiry{Before: h.Now, Channel: notes.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Store.MessageByID(t.Context(), expiring.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("an expired message with cards stayed: %v", err)
	}
}
