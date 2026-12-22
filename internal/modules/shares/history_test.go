// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"
	"github.com/data-insights-ai/aiyori/internal/modules/shares/sharestest"
)

// before posts text in Acme's channel an hour before it was shared.
func (s sides) before(text string) chat.MessageView {
	now := s.a.now
	s.a.now = now.Add(-time.Hour)
	m := s.a.post(s.aCtx, s.aChan.ID, text)
	s.a.now = now
	return m
}

// History from before the share stays on its side whatever happens to it
// later: an edit, an answer that changed and a deletion send nothing, not
// even that the message was there.
func TestHistoryStaysWhenItChanges(t *testing.T) {
	s := shared(t, nil)
	m, answer := s.before("secret plan"), s.before("secret answer")
	text := "secret plan, typo fixed"
	if _, err := s.a.chats.Edit(s.aCtx, m.ID, &text); err != nil {
		t.Fatal(err)
	}
	deliver(t, s.a, s.aChan.ID, m.ID)
	if err := s.a.chatStore.SetAnswer(t.Context(), answer.ID, chat.Answer{State: chat.AnswerDone}); err != nil {
		t.Fatal(err)
	}
	deliver(t, s.a, s.aChan.ID, answer.ID)
	if err := s.a.chats.Delete(s.aCtx, m.ID); err != nil {
		t.Fatal(err)
	}
	deliver(t, s.a, s.aChan.ID, m.ID)
	for _, id := range []uuid.UUID{m.ID, answer.ID} {
		if c, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, id); !errors.Is(err, chat.ErrNotFound) {
			t.Errorf("history at the other side: %q, %v", c.Markdown, err)
		}
	}
	if sent := s.a.sender.Requests(); len(sent) != 0 {
		t.Errorf("%d requests about history, want none", len(sent))
	}
}

// An edit that waited to be sent when this side was updated is history
// too: what is sent is decided when it is sent.
func TestQueuedHistoryIsNotSent(t *testing.T) {
	s := shared(t, nil)
	m := s.before("secret plan")
	at := s.a.now
	err := s.a.store.QueueShareDelivery(t.Context(), shares.ShareDelivery{
		ID: uuid.NewV7(), ShareID: s.aShare.ID, Kind: shares.ShareMessage, SubjectID: m.ID, NextAttemptAt: &at,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.a.service.DeliverDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	if d := s.a.store.ShareDeliveries(); len(d) != 1 || d[0].Status != egress.DeliverySkipped || len(s.a.sender.Requests()) != 0 {
		t.Errorf("deliveries %+v, %d requests; want it skipped", d, len(s.a.sender.Requests()))
	}
}

// A message of the history the other side did get (0.5.0 sent it when it
// was edited) is still deleted there, however long ago it went across.
func TestADeletionReachesTheHistoryThatCrossed(t *testing.T) {
	s := shared(t, nil)
	s.a.now, s.b.now = s.a.now.Add(-time.Hour), s.a.now
	m := sharestest.IDAt(s.a.now)
	posted, err := s.a.chats.Post(s.aCtx, s.aChan.ID, chat.NewMessage{ID: m, Markdown: "secret plan"})
	if err != nil {
		t.Fatal(err)
	}
	s.a.now = s.b.now
	// What 0.5.0 did: the message at the other side, its delivery logged.
	_, _, _, err = s.send(t, map[string]any{"id": m, "authorId": s.aID, "authorName": "Alice", "markdown": posted.Markdown, "changedAt": s.a.now})
	if err != nil {
		t.Fatal(err)
	}
	s.a.logDelivered(t, s.aShare.ID, m)
	s.a.now = s.a.now.Add(60 * 24 * time.Hour)
	s.b.now = s.a.now
	if err := s.a.service.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := s.a.chats.Delete(s.aCtx, m); err != nil {
		t.Fatal(err)
	}
	deliver(t, s.a, s.aChan.ID, m)
	if c, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, m); err != nil || !c.Deleted() {
		t.Errorf("the copy after the deletion: %q, %v", c.Markdown, err)
	}
}

// logDelivered puts a delivered message into h's delivery log.
func (h *harness) logDelivered(t *testing.T, shareID, messageID uuid.UUID) {
	t.Helper()
	at, lease := h.now, h.now.Add(time.Minute)
	if err := h.store.QueueShareDelivery(t.Context(), shares.ShareDelivery{
		ID: uuid.NewV7(), ShareID: shareID, Kind: shares.ShareMessage, SubjectID: messageID, NextAttemptAt: &at,
	}); err != nil {
		t.Fatal(err)
	}
	d, ok, err := h.store.ClaimShareDelivery(t.Context(), at, lease)
	if err != nil || !ok {
		t.Fatalf("claim: %t, %v", ok, err)
	}
	d.Status, d.NextAttemptAt, d.UpdatedAt = egress.DeliveryDelivered, nil, at
	if err := h.store.FinishShareDelivery(t.Context(), d, lease); err != nil {
		t.Fatal(err)
	}
}
