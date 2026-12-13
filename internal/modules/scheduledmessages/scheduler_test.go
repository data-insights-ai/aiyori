// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessages_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/messages"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages/scheduledmessagestest"
)

// lossyChat posts, then loses the answer once: what an instance sees when
// it dies right after chat committed.
type lossyChat struct {
	*messages.Service
	lost bool
}

func (c *lossyChat) Post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error) {
	m, err := c.Service.Post(ctx, channelID, in)
	if err == nil && !c.lost {
		c.lost = true
		return chat.MessageView{}, errors.New("connection lost")
	}
	return m, err
}

func TestARetriedSendPostsOnce(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	lossy := &lossyChat{Service: messages.New(h.Chats.Chats, h.ChatStore)}
	service := scheduledmessages.NewService(h.Store, lossy, h.Parts, h.Accounts,
		scheduledmessages.WithClock(func() time.Time { return h.Now }), scheduledmessages.WithLease(time.Minute))
	messages := (service)
	ada, _ := h.Person()
	c := h.Channel(ada, "general")
	m := h.Schedule(ada, c.ID, "once", time.Hour)
	h.Now = h.Now.Add(time.Hour)
	if _, err := service.RunDue(t.Context()); err == nil {
		t.Fatal("the lost answer is reported")
	}
	if err := messages.CancelScheduled(ada, m.ID); !errors.Is(err, scheduledmessages.ErrConflict) {
		t.Errorf("cancel while being sent: %v", err)
	}
	if n, _ := service.RunDue(t.Context()); n != 0 {
		t.Errorf("retried within the lease: %d", n)
	}
	h.Now = h.Now.Add(time.Minute)
	if n, err := service.RunDue(t.Context()); n != 1 || err != nil {
		t.Fatalf("retry: %d, %v", n, err)
	}
	if texts := h.Messages(ada, c.ID); len(texts) != 1 {
		t.Errorf("posted %d times", len(texts))
	}
	if _, err := messages.ScheduledMessage(ada, m.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("still listed: %v", err)
	}
}

func TestSeveralInstancesSendEachMessageOnce(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t, scheduledmessages.WithBatch(3))
	ada, _ := h.Person()
	c := h.Channel(ada, "general")
	for range 10 {
		h.Schedule(ada, c.ID, "hello", time.Minute)
	}
	h.Now = h.Now.Add(time.Minute)
	clock := scheduledmessages.WithClock(func() time.Time { return h.Now })
	second := scheduledmessages.NewService(h.Store, messages.New(h.Chats.Chats, h.ChatStore), h.Parts, h.Accounts, clock, scheduledmessages.WithBatch(3))
	instances := []*scheduledmessages.Service{h.Service, second}
	var wg sync.WaitGroup
	for _, s := range instances {
		wg.Go(func() {
			if _, err := s.RunDue(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if texts := h.Messages(ada, c.ID); len(texts) != 10 {
		t.Errorf("posted %d", len(texts))
	}
}

// takenChat refuses the first post: its id belongs to another message.
type takenChat struct {
	*messages.Service
	refused []uuid.UUID
}

func (c *takenChat) Post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error) {
	if len(c.refused) == 0 {
		c.refused = append(c.refused, in.ID)
		return chat.MessageView{}, chat.ErrIDTaken
	}
	return c.Service.Post(ctx, channelID, in)
}

// A taken id is no reason to fail the message: the next claim gives it a
// new one, and it is posted.
func TestATakenIDIsReplaced(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	taken := &takenChat{Service: messages.New(h.Chats.Chats, h.ChatStore)}
	service := scheduledmessages.NewService(h.Store, taken, h.Parts, h.Accounts, scheduledmessages.WithClock(func() time.Time { return h.Now }))
	ada, _ := h.Person()
	c := h.Channel(ada, "general")
	h.Schedule(ada, c.ID, "once", time.Hour)
	h.Now = h.Now.Add(time.Hour)
	if _, err := service.RunDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, _ := h.Parts.Messages(ada, c.ID, uuid.UUID{}, 10)
	if len(page.Items) != 1 || page.Items[0].ID == taken.refused[0] {
		t.Errorf("posted %+v, refused %v", page.Items, taken.refused)
	}
}

// stuckChat never answers until its caller gives up.
type stuckChat struct{ *messages.Service }

func (stuckChat) Post(ctx context.Context, _ uuid.UUID, _ chat.NewMessage) (chat.MessageView, error) {
	<-ctx.Done()
	return chat.MessageView{}, ctx.Err()
}

// A send ends at half the lease, before another instance may retry it.
func TestASendEndsWithinTheLease(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	service := scheduledmessages.NewService(h.Store, stuckChat{messages.New(h.Chats.Chats, h.ChatStore)}, h.Parts, h.Accounts,
		scheduledmessages.WithClock(func() time.Time { return h.Now }), scheduledmessages.WithLease(2*time.Millisecond))
	messages := (service)
	ada, _ := h.Person()
	c := h.Channel(ada, "general")
	m := h.Schedule(ada, c.ID, "stuck", time.Hour)
	h.Now = h.Now.Add(time.Hour)
	if _, err := service.RunDue(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("run: %v", err)
	}
	if got, _ := messages.ScheduledMessage(ada, m.ID); got.State != scheduledmessages.StateScheduled || got.ClaimedUntil.IsZero() {
		t.Errorf("a timed-out send stays claimed for a retry: %+v", got)
	}
}

// A retry asks chat first: the earlier attempt posted, so the message is
// sent, though its key was revoked in between and a new post would fail.
func TestARetryAfterAPostIsSentThoughTheKeyIsGone(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	lossy := &lossyChat{Service: messages.New(h.Chats.Chats, h.ChatStore)}
	service := scheduledmessages.NewService(h.Store, lossy, h.Parts, h.Accounts, scheduledmessages.WithClock(func() time.Time { return h.Now }))
	messages := (service)
	ada, adaID := h.Person()
	c := h.Channel(ada, "general")
	key := h.Key(adaID, identity.ScopeChatWrite, identity.ScopeScheduleWrite)
	m := h.Schedule(key, c.ID, "posted once", time.Hour)
	h.Now = h.Now.Add(time.Hour)
	if _, err := service.RunDue(t.Context()); err == nil {
		t.Fatal("the lost answer is reported")
	}
	p, _ := identity.PrincipalFrom(key)
	delete(h.Accounts.Keys, p.KeyID)
	h.Now = h.Now.Add(scheduledmessages.DefaultLease)
	if _, err := service.RunDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := messages.ScheduledMessage(ada, m.ID); !errors.Is(err, scheduledmessages.ErrNotFound) {
		t.Errorf("not stored as sent: %v", err)
	}
	if texts := h.Messages(ada, c.ID); len(texts) != 1 {
		t.Errorf("posted %d times", len(texts))
	}
}

// failingChat fails its first post before posting anything.
type failingChat struct {
	*messages.Service
	ids []uuid.UUID
}

func (c *failingChat) Post(ctx context.Context, channelID uuid.UUID, in chat.NewMessage) (chat.MessageView, error) {
	c.ids = append(c.ids, in.ID)
	if len(c.ids) == 1 {
		return chat.MessageView{}, errors.New("database gone")
	}
	return c.Service.Post(ctx, channelID, in)
}

// A retry whose earlier attempt never posted keeps its id: an attempt
// that still commits would otherwise post the message a second time.
func TestARetryThatNeverPostedKeepsItsID(t *testing.T) {
	h := scheduledmessagestest.NewHarness(t)
	failing := &failingChat{Service: messages.New(h.Chats.Chats, h.ChatStore)}
	service := scheduledmessages.NewService(h.Store, failing, h.Parts, h.Accounts, scheduledmessages.WithClock(func() time.Time { return h.Now }))
	ada, _ := h.Person()
	c := h.Channel(ada, "general")
	h.Schedule(ada, c.ID, "late", time.Hour)
	h.Now = h.Now.Add(time.Hour)
	if _, err := service.RunDue(t.Context()); err == nil {
		t.Fatal("the failure is reported")
	}
	h.Now = h.Now.Add(scheduledmessages.DefaultLease)
	if _, err := service.RunDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, _ := h.Parts.Messages(ada, c.ID, uuid.UUID{}, 10)
	if len(failing.ids) != 2 || failing.ids[0] != failing.ids[1] || len(page.Items) != 1 || page.Items[0].ID != failing.ids[0] {
		t.Errorf("attempts %v, posted %+v", failing.ids, page.Items)
	}
}
