// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
	"github.com/data-insights-ai/aiyori/internal/notify/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// heldReactions answers the first question for reactions with none, as
// it was before a reaction was given again, once the test lets it go on;
// every later one with bob's reaction.
type heldReactions struct {
	*notifytest.Conversations
	bob     uuid.UUID
	calls   atomic.Int32
	reading chan struct{}
	release chan struct{}
}

func (h *heldReactions) Reactions(_ context.Context, _ uuid.UUID, messages []notify.MessageIn) (map[uuid.UUID][]notify.Reaction, error) {
	if h.calls.Add(1) == 1 {
		close(h.reading)
		<-h.release
		return nil, nil
	}
	out := map[uuid.UUID][]notify.Reaction{}
	for _, m := range messages {
		out[m.MessageID] = []notify.Reaction{{UserID: h.bob, Emoji: "👍", At: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)}}
	}
	return out, nil
}

// Two replicas deliver bob's reaction taken back and given again at once.
// The later delivery waits for the earlier one's lock on the entry and
// then reads the reaction, so the entry stands, as bob's reaction does.
func TestDeliveriesOfOneMessagesReactionsTakeTurns(t *testing.T) {
	pool, _ := testdb.New(t)
	ada, bob, channel, message := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	talk := &heldReactions{Conversations: notifytest.NewConversations(), bob: bob, reading: make(chan struct{}), release: make(chan struct{})}
	talk.MembersOf[channel] = []uuid.UUID{ada, bob}
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	core := notify.NewService(store, talk)
	service := module.NewNotifications(core, module.NewNotifyParts(core, store))
	r := notify.Request{
		ID: notify.ReactionRequestID(message, ada), ChannelID: channel, MessageID: message, ActorID: bob,
		Recipients: []notify.Recipient{{UserID: ada, Source: notify.SourceReaction}},
	}
	payload, err := r.Payload()
	if err != nil {
		t.Fatal(err)
	}
	var running sync.WaitGroup
	deliver := func(done chan<- error) {
		running.Go(func() { done <- service.Deliver(context.Background(), r.Type(), payload) })
	}
	takenBack, givenAgain := make(chan error, 1), make(chan error, 1)
	// A failing wait lets the held delivery go, so its transaction ends
	// before the database is dropped.
	letGo := sync.OnceFunc(func() { close(talk.release) })
	t.Cleanup(func() {
		letGo()
		running.Wait()
	})
	deliver(takenBack)
	<-talk.reading
	deliver(givenAgain)
	testdb.AwaitLockWait(t, pool, 1)
	letGo()
	for _, done := range []chan error{takenBack, givenAgain} {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.RequestNotification(t.Context(), ada, r.ID)
	if err != nil || got.ActorID != bob || !got.Unread() {
		t.Errorf("entry = %+v, %v; want ada's entry naming bob, whose reaction stands", got, err)
	}
}
