// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package scheduledmessagestest

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module/moduletest"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts"
	"github.com/data-insights-ai/aiyori/internal/modules/drafts/draftstest"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders"
	"github.com/data-insights-ai/aiyori/internal/modules/reminders/reminderstest"
	"github.com/data-insights-ai/aiyori/internal/modules/scheduledmessages"
)

// Harness is the scheduled messages service on the real chat service, all
// on in-memory stores and one fake clock, with the drafts and reminders
// services its summary counts.
type Harness struct {
	*moduletest.Chats
	Store     *Store
	Service   *scheduledmessages.Service
	Drafts    *drafts.Service
	Reminders *reminders.Service
}

// NewHarness builds the harness.
func NewHarness(t testing.TB, opts ...scheduledmessages.Option) *Harness {
	h := &Harness{Chats: moduletest.NewChats(t)}
	h.Store = NewStore(h.Clock)
	h.Service = scheduledmessages.NewService(h.Store, h.Parts, h.Parts, h.Accounts,
		append([]scheduledmessages.Option{scheduledmessages.WithClock(h.Clock)}, opts...)...)
	h.Drafts = drafts.NewService(draftstest.NewStore(), h.Parts, drafts.WithClock(h.Clock))
	h.Reminders = reminders.NewService(reminderstest.NewStore(h.Clock), h.Chats.Chats, h.Accounts, reminders.WithClock(h.Clock))
	return h
}

// Schedule schedules text in the channel in the given time from now.
func (h *Harness) Schedule(ctx context.Context, channelID uuid.UUID, text string, in time.Duration) scheduledmessages.Scheduled {
	h.T.Helper()
	m, err := h.Service.Schedule(ctx, scheduledmessages.NewScheduled{ChannelID: channelID, Markdown: text, SendAt: h.Now.Add(in)})
	if err != nil {
		h.T.Fatalf("schedule: %v", err)
	}
	return m
}

// Summary is the caller's summary with the harness's drafts and reminders.
func (h *Harness) Summary(ctx context.Context) (scheduledmessages.Summary, error) {
	return h.Service.Summary(ctx, h.Drafts, h.Reminders)
}

// Run runs the messages' and the reminders' rounds once and returns how
// many they handled.
func (h *Harness) Run() int {
	h.T.Helper()
	n, err := h.Service.RunDue(h.T.Context())
	due, dueErr := h.Reminders.RunDue(h.T.Context())
	if err != nil || dueErr != nil {
		h.T.Fatalf("run due: %v, %v", err, dueErr)
	}
	return n + due
}

// EventsOf is the committed events of one type.
func (h *Harness) EventsOf(t scheduledmessages.EventType) []scheduledmessages.Event {
	var out []scheduledmessages.Event
	for _, e := range h.Store.Events() {
		if e.Type == t {
			out = append(out, e)
		}
	}
	return out
}
