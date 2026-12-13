// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package inbox_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/inbox"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
)

// Read notifications go after the shorter retention, all after the longer.
func TestPruneKeepsWhatIsWithinRetention(t *testing.T) {
	h := notifytest.NewHarness(t)
	ada, adaID := h.Person()
	_, bobID := h.Person()
	c := h.Channel(adaID, bobID)
	for range 3 {
		h.Deliver(h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention}))
	}
	first := h.Store.All()[0]
	if err := h.Inbox.MarkRead(ada, first.ID); err != nil {
		t.Fatal(err)
	}
	h.Now = h.Now.Add(48 * time.Hour)
	h.Deliver(h.Message(c, bobID, notify.Recipient{UserID: adaID, Source: notify.SourceMention}))
	removed, err := h.Inbox.Prune(t.Context(), inbox.Retention{Read: 24 * time.Hour, All: 72 * time.Hour})
	if err != nil || removed != 1 {
		t.Fatalf("Prune = %d, %v; want the read one", removed, err)
	}
	h.Now = h.Now.Add(48 * time.Hour)
	if removed, _ := h.Inbox.Prune(t.Context(), inbox.Retention{Read: 24 * time.Hour, All: 72 * time.Hour}); removed != 2 {
		t.Errorf("second Prune removed %d, want the two older than 72h", removed)
	}
}

// Prune deletes batch after batch until a batch comes back short.
func TestPruneDeletesInBatches(t *testing.T) {
	h := notifytest.NewHarness(t, notify.WithPruneBatch(2))
	store, talk := h.Store, h.Conversations
	ada, bob, c := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	talk.MembersOf[c] = []uuid.UUID{ada, bob}
	for range 5 {
		r := notify.NewRequest()
		r.ChannelID, r.MessageID, r.ActorID = c, uuid.NewV7(), bob
		r.Recipients = []notify.Recipient{{UserID: ada, Source: notify.SourceMention}}
		payload, _ := r.Payload()
		if err := h.Deliveries.Deliver(t.Context(), r.Type(), payload); err != nil {
			t.Fatal(err)
		}
	}
	h.Now = h.Now.Add(time.Hour)
	removed, err := h.Inbox.Prune(t.Context(), inbox.Retention{Read: time.Minute, All: time.Minute})
	if err != nil || removed != 5 || len(store.All()) != 0 {
		t.Errorf("Prune = %d, %v, %d left; want all 5 in three batches", removed, err, len(store.All()))
	}
}
