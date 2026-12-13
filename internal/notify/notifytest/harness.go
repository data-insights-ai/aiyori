// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notifytest

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/availability"
	"github.com/data-insights-ai/aiyori/internal/notify/fanout"
	"github.com/data-insights-ai/aiyori/internal/notify/inbox"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// Harness is notify and its parts on the fakes, with a clock the test
// sets, for the tests of notify's parts.
type Harness struct {
	T             *testing.T
	Store         *Store
	Conversations *Conversations
	Service       *notify.Service
	Inbox         *inbox.Service
	Preferences   *preferences.Service
	Availability  *availability.Service
	Deliveries    *fanout.Service
	Now           time.Time
}

// NewHarness builds notify with opts on a Friday morning in Vienna.
func NewHarness(t *testing.T, opts ...notify.Option) *Harness {
	h := &Harness{T: t, Store: NewStore(), Conversations: NewConversations(),
		Now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)}
	h.Service = notify.NewService(h.Store, h.Conversations, append([]notify.Option{notify.WithClock(func() time.Time { return h.Now })}, opts...)...)
	h.Inbox, h.Preferences = inbox.New(h.Service, h.Store), preferences.New(h.Service, h.Store)
	h.Availability, h.Deliveries = availability.New(h.Service, h.Store), fanout.New(h.Service, h.Store)
	return h
}

// Person is a new member signed in.
func (h *Harness) Person() (context.Context, uuid.UUID) {
	id := uuid.NewV7()
	return identity.WithPrincipal(h.T.Context(), identity.Principal{UserID: id, Role: identity.RoleMember}), id
}

// Channel makes a conversation of the people.
func (h *Harness) Channel(members ...uuid.UUID) uuid.UUID {
	id := uuid.NewV7()
	h.Conversations.MembersOf[id] = members
	return id
}

// Deliver hands m to notify as the outbox relay does.
func (h *Harness) Deliver(m notify.Message) {
	h.T.Helper()
	payload, err := m.Payload()
	if err != nil {
		h.T.Fatal(err)
	}
	if err := h.Deliveries.Deliver(h.T.Context(), m.Type(), payload); err != nil {
		h.T.Fatalf("deliver: %v", err)
	}
}

// Message asks for notifications about a new message of actor.
func (h *Harness) Message(channelID, actor uuid.UUID, recipients ...notify.Recipient) notify.Request {
	r := notify.NewRequest()
	r.ChannelID, r.MessageID, r.ActorID, r.Recipients = channelID, uuid.NewV7(), actor, recipients
	return r
}

// List is the caller's first page of notifications.
func (h *Harness) List(ctx context.Context) inbox.List {
	h.T.Helper()
	l, err := h.Inbox.Notifications(ctx, uuid.UUID{}, false, 0)
	if err != nil {
		h.T.Fatal(err)
	}
	return l
}

// Update changes the caller's settings.
func (h *Harness) Update(ctx context.Context, change preferences.SettingsChange) {
	h.T.Helper()
	if _, err := h.Preferences.UpdateSettings(ctx, change); err != nil {
		h.T.Fatalf("update settings: %v", err)
	}
}

// Workdays is a schedule of Monday to Friday from start to end, in
// minutes of the day.
func Workdays(start, end int) notify.Schedule {
	s := notify.Schedule{Enabled: true}
	for d := time.Monday; d <= time.Friday; d++ {
		s.Days[d] = &notify.Hours{Start: start, End: end}
	}
	return s
}
