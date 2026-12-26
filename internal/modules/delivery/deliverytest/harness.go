// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package deliverytest

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
)

// Harness is notify's service on its fakes with the module behind its
// Delivery port, as the api wires them, for the tests of the module's
// parts; the relay's jobs are run by hand (SendPushes, through Hear).
type Harness struct {
	t             *testing.T
	Store         *notifytest.Store
	Conversations *notifytest.Conversations
	Notify        *notify.Service
	// Parts are notify's parts on Notify.
	Parts   module.NotifyParts
	Choices *Store
	Service *delivery.Service
	// Built is called with each service the harness builds, so a part
	// rebuilds on it; Hear runs the push part's handler of an event (Hears).
	Built   func(*delivery.Service)
	Hear    func(ctx context.Context, event notify.EventType, payload []byte) error
	Pending []notify.Event // the notifications created and messages alerted since the last SendPushes
	Now     time.Time
	// Logs holds what the module logged, as text.
	Logs    *bytes.Buffer
	outside *Outside
}

// NewHarness builds the module without push and mail, calling built with
// its service.
func NewHarness(t *testing.T, built func(*delivery.Service)) *Harness {
	// A Friday morning in Vienna.
	h := &Harness{t: t, Store: notifytest.NewStore(), Conversations: notifytest.NewConversations(), Choices: NewStore(), Built: built, Logs: &bytes.Buffer{},
		Now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)}
	h.Notify = notify.NewService(h.Store, h.Conversations, notify.WithClock(func() time.Time { return h.Now }))
	h.Parts = module.NewNotifyParts(h.Notify, h.Store)
	h.build(NewOutside(), false)
	return h
}

// Outside rebuilds the module with fake push, presence, mail and
// directory, and returns the fake.
func (h *Harness) Outside() *Outside {
	o := NewOutside()
	h.outside = o
	h.build(o, true)
	return o
}

// build builds the module on o; without configured, the server sends
// neither push nor mail.
func (h *Harness) build(o *Outside, configured bool) {
	p := delivery.Ports{
		Store: h.Choices, Notify: module.NewNotifications(h.Notify, h.Parts), Messages: o, Presence: o, Directory: o,
		PublicURL: "https://chat.example.org", Now: func() time.Time { return h.Now },
		Logger: slog.New(slog.NewTextHandler(h.Logs, nil)),
	}
	if configured {
		p.Push, p.Mail, p.Later, p.TestPushes, p.Confirmations, p.Withdrawals = o, o.Mailer(), o, o, o, o
	}
	h.Service = delivery.NewService(p)
	h.Notify.SetDelivery(h.Service)
	h.Built(h.Service)
}

// Person is a new member, signed in.
func (h *Harness) Person() (context.Context, uuid.UUID) {
	id := uuid.NewV7()
	return identity.WithPrincipal(h.t.Context(), identity.Principal{UserID: id, Role: identity.RoleMember}), id
}

// Channel makes a conversation of the people.
func (h *Harness) Channel(members ...uuid.UUID) uuid.UUID {
	id := uuid.NewV7()
	h.Conversations.MembersOf[id] = members
	return id
}

// Deliver hands a request to notify as the relay does; the module hears
// of the notifications it creates and the messages that alerted at the
// next SendPushes.
func (h *Harness) Deliver(m notify.Message) {
	h.t.Helper()
	payload, err := m.Payload()
	if err != nil {
		h.t.Fatal(err)
	}
	if r, ok := m.(notify.Request); ok && h.outside != nil && r.MessageID != (uuid.UUID{}) {
		h.outside.PostedTimes[r.MessageID], h.outside.Priorities[r.MessageID], h.outside.Authors[r.MessageID] = h.Now, r.Priority, r.ActorID
	}
	if err := h.Parts.Fanout.Deliver(h.t.Context(), m.Type(), payload); err != nil {
		h.t.Fatalf("deliver: %v", err)
	}
	for _, e := range h.Store.Events() {
		if e.Type == notify.NotificationCreated || e.Type == notify.MessageAlerted {
			h.Pending = append(h.Pending, e)
		}
	}
}

// SendPushes runs the module's jobs of the notifications created since
// the last.
func (h *Harness) SendPushes() {
	h.t.Helper()
	pending := h.Pending
	h.Pending = nil
	for _, e := range pending {
		payload, err := e.Payload()
		if err != nil {
			h.t.Fatal(err)
		}
		if err := h.Hear(h.t.Context(), e.Type, payload); err != nil {
			h.t.Fatal(err)
		}
	}
}

// Message asks for notifications about a new message of actor.
func (h *Harness) Message(channelID, actor uuid.UUID, recipients ...notify.Recipient) notify.Request {
	r := notify.NewRequest()
	r.ChannelID, r.MessageID, r.ActorID, r.Recipients = channelID, uuid.NewV7(), actor, recipients
	return r
}

// Update changes the caller's notification settings.
func (h *Harness) Update(ctx context.Context, change preferences.SettingsChange) {
	h.t.Helper()
	if _, err := h.Parts.Preferences.UpdateSettings(ctx, change); err != nil {
		h.t.Fatalf("update settings: %v", err)
	}
}

// View is what notify shows of the caller's choice.
func (h *Harness) View(ctx context.Context) notify.DeliveryView {
	h.t.Helper()
	p, err := h.Parts.Preferences.Preferences(ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	return p.Delivery
}

// CheckTexts fails the test unless every text is in English, German and
// Spanish.
func CheckTexts(t *testing.T, texts delivery.Texts) {
	t.Helper()
	for _, language := range []string{"de", "es"} {
		for key := range texts["en"] {
			if texts[language][key] == "" {
				t.Errorf("%s lacks %s", language, key)
			}
		}
		if len(texts[language]) != len(texts["en"]) {
			t.Errorf("%s has keys English lacks", language)
		}
	}
}
