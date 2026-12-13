// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/inbox"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
	"github.com/data-insights-ai/aiyori/internal/notify/postgres"
	"github.com/data-insights-ai/aiyori/internal/notify/preferences"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

type flow struct {
	t       *testing.T
	service module.Notifications
	talk    *notifytest.Conversations
	now     time.Time
}

func newFlow(t *testing.T, opts ...notify.Option) *flow {
	pool, _ := testdb.New(t)
	f := &flow{t: t, talk: notifytest.NewConversations(), now: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)}
	opts = append(opts, notify.WithClock(func() time.Time { return f.now }))
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	core := notify.NewService(store, f.talk, opts...)
	f.service = module.NewNotifications(core, module.NewNotifyParts(core, store))
	return f
}

func as(id uuid.UUID) context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{UserID: id, Role: identity.RoleMember})
}

func (f *flow) deliver(m notify.Message) {
	f.t.Helper()
	payload, err := m.Payload()
	if err == nil {
		err = f.service.Deliver(context.Background(), m.Type(), payload)
	}
	if err != nil {
		f.t.Fatalf("deliver: %v", err)
	}
}

// The service's flows against the real schema, as the app login: every
// query, constraint and grant they need.
func TestSettingsAgainstPostgreSQL(t *testing.T) {
	f := newFlow(t)
	ada, channel := uuid.NewV7(), uuid.NewV7()
	f.talk.MembersOf[channel] = []uuid.UUID{ada}
	schedule := notify.Schedule{Enabled: true}
	schedule.Days[time.Monday] = &notify.Hours{Start: 540, End: 1020}
	p, err := f.service.UpdateSettings(as(ada), preferences.SettingsChange{
		Level: notify.LevelAll, Keywords: []string{"deploy"}, TimeZone: "Europe/Vienna", Schedule: schedule,
	})
	if err != nil || p.Schedule.Days[time.Monday] == nil || p.Schedule.Days[time.Monday].End != 1020 || !slices.Equal(p.Keywords, []string{"deploy"}) {
		t.Fatalf("UpdateSettings = %+v, %v", p.Settings, err)
	}
	if p, err = f.service.SetDND(as(ada), f.now.Add(time.Hour)); err != nil || !p.DND.Active || p.Level != notify.LevelAll {
		t.Fatalf("SetDND = %+v, %v", p, err)
	}
	if p, err = f.service.EndDND(as(ada)); err != nil || p.DND.Reason == notify.ReasonManual {
		t.Fatalf("EndDND = %+v, %v", p.DND, err)
	}
	if _, err := f.service.SetChannel(as(ada), notify.ChannelSettings{ChannelID: channel, Level: notify.LevelNothing, Muted: true}); err != nil {
		t.Fatal(err)
	}
	if p, _ = f.service.Preferences(as(ada)); len(p.Channels) != 1 || p.Channels[0].Level != notify.LevelNothing || !p.Channels[0].Muted {
		t.Errorf("channels = %+v", p.Channels)
	}
	if _, err := f.service.SetChannel(as(ada), notify.ChannelSettings{ChannelID: channel}); err != nil {
		t.Fatal(err)
	}
	if p, _ = f.service.Preferences(as(ada)); len(p.Channels) != 0 {
		t.Errorf("channels after reset = %+v", p.Channels)
	}
	if got, err := f.service.Availability(as(ada), []uuid.UUID{ada, uuid.NewV7()}); err != nil || len(got) != 2 {
		t.Errorf("Availability = %+v, %v", got, err)
	}
}

func TestNotificationsAgainstPostgreSQL(t *testing.T) {
	f := newFlow(t)
	ada, bob, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	f.talk.MembersOf[channel] = []uuid.UUID{ada, bob}
	_, err := f.service.UpdateSettings(as(ada), preferences.SettingsChange{Level: notify.LevelMentions, Keywords: []string{"deploy"}, TimeZone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	direct := notify.NewRequest()
	direct.ChannelID, direct.MessageID, direct.ActorID = channel, uuid.NewV7(), bob
	direct.Recipients = []notify.Recipient{{UserID: ada, Source: notify.SourceMention}}
	f.deliver(direct)
	f.deliver(direct)
	keyword := notify.NewRequest()
	keyword.ChannelID, keyword.MessageID, keyword.ActorID, keyword.ThreadRootID, keyword.Keywords = channel, uuid.NewV7(), bob, direct.MessageID, true
	f.talk.Texts[keyword.MessageID] = "Deploy at noon"
	f.deliver(keyword)

	list, err := f.service.Notifications(as(ada), uuid.UUID{}, true, 0)
	if err != nil || len(list.Items) != 2 || list.Unread != 2 || list.Items[0].Source != notify.SourceKeyword {
		t.Fatalf("Notifications = %+v, %v", list, err)
	}
	f.deliver(notify.Seen{UserID: ada, ChannelID: channel, UpTo: keyword.MessageID})
	if list, _ = f.service.Notifications(as(ada), uuid.UUID{}, true, 0); len(list.Items) != 1 || list.Items[0].ThreadRootID != direct.MessageID {
		t.Errorf("after reading the channel: %+v, want the reply left", list.Items)
	}
	if n, err := f.service.Notification(t.Context(), list.Items[0].ID); err != nil || n.RecipientID != ada || n.ThreadRootID != direct.MessageID {
		t.Errorf("Notification = %+v, %v", n, err)
	}
	if _, err := f.service.Notification(t.Context(), uuid.NewV7()); !errors.Is(err, notify.ErrNotFound) {
		t.Errorf("Notification of no id: %v", err)
	}
	if err := f.service.MarkRead(as(bob), list.Items[0].ID); !errors.Is(err, notify.ErrNotFound) {
		t.Errorf("bob marks ada's: %v", err)
	}
	if err := f.service.MarkAllRead(as(ada), notify.Filter{ThreadRootID: direct.MessageID}); err != nil {
		t.Fatal(err)
	}
	if err := f.service.MarkRead(as(ada), list.Items[0].ID); err != nil {
		t.Errorf("marking a read one again: %v", err)
	}
	if in, err := f.service.Inbox(as(ada)); err != nil || len(in.Mentions)+len(in.Threads) != 0 {
		t.Errorf("Inbox = %+v, %v", in, err)
	}
}

// A notification about a message read already is stored read, in the
// channel and in a thread; reading leaves a reminder unread.
func TestReadNotificationsAgainstPostgreSQL(t *testing.T) {
	f := newFlow(t)
	ada, bob, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	f.talk.MembersOf[channel] = []uuid.UUID{ada, bob}
	direct := notify.NewRequest()
	direct.ChannelID, direct.MessageID, direct.ActorID = channel, uuid.NewV7(), bob
	direct.Recipients = []notify.Recipient{{UserID: ada, Source: notify.SourceMention}}
	reply := notify.NewRequest()
	reply.ChannelID, reply.MessageID, reply.ActorID, reply.ThreadRootID = channel, uuid.NewV7(), bob, direct.MessageID
	reply.Recipients = []notify.Recipient{{UserID: ada, Source: notify.SourceMention}}
	f.talk.ReadTo[channel] = map[uuid.UUID]uuid.UUID{ada: direct.MessageID}
	f.talk.ReadTo[direct.MessageID] = map[uuid.UUID]uuid.UUID{ada: reply.MessageID}
	f.deliver(direct)
	f.deliver(reply)
	if list, err := f.service.Notifications(as(ada), uuid.UUID{}, false, 0); err != nil || len(list.Items) != 2 || list.Unread != 0 {
		t.Fatalf("Notifications = %+v, %v; want 2 read", list, err)
	}
	reminder := notify.NewRequest()
	reminder.ChannelID, reminder.MessageID = channel, direct.MessageID
	reminder.Subject = notify.Subject{Kind: "reminder", ID: uuid.NewV7()}
	reminder.Recipients = []notify.Recipient{{UserID: ada, Source: "reminder"}}
	f.deliver(reminder)
	f.deliver(notify.Seen{UserID: ada, ChannelID: channel, UpTo: uuid.Max()})
	f.deliver(notify.Seen{UserID: ada, ChannelID: channel, ThreadRootID: direct.MessageID, UpTo: uuid.Max()})
	if list, err := f.service.Notifications(as(ada), uuid.UUID{}, true, 0); err != nil || len(list.Items) != 1 || list.Items[0].Source != "reminder" {
		t.Errorf("unread = %+v, %v; want the reminder", list, err)
	}
}

// Retention against the real schema: a deleted message's notifications
// are marked read by its id, a left conversation's by person and channel,
// and the prune may delete.
func TestRetentionAgainstPostgreSQL(t *testing.T) {
	f := newFlow(t, notify.WithPruneBatch(1)) // one row per statement: the loop runs
	ada, bob, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	f.talk.MembersOf[channel] = []uuid.UUID{ada, bob}
	request := func() notify.Request {
		r := notify.NewRequest()
		r.ChannelID, r.MessageID, r.ActorID = channel, uuid.NewV7(), bob
		r.Recipients = []notify.Recipient{{UserID: ada, Source: notify.SourceMention}}
		f.deliver(r)
		return r
	}
	deleted := request()
	request()
	f.deliver(notify.Gone{MessageID: deleted.MessageID})
	if l, err := f.service.Notifications(as(ada), uuid.UUID{}, true, 10); err != nil || len(l.Items) != 1 {
		t.Fatalf("unread after the delete = %+v, %v", l, err)
	}
	f.deliver(notify.Gone{UserID: ada, ChannelID: channel})
	if l, err := f.service.Notifications(as(ada), uuid.UUID{}, true, 10); err != nil || len(l.Items) != 0 {
		t.Fatalf("unread after leaving = %+v, %v", l, err)
	}
	f.now = f.now.Add(time.Hour)
	removed, err := f.service.Prune(t.Context(), inbox.Retention{Read: time.Minute, All: 24 * time.Hour})
	if err != nil || removed != 2 {
		t.Errorf("Prune = %d, %v; want both read ones", removed, err)
	}
}

// Three changes of one person's settings at once all hold: each waits for
// the other's lock instead of writing over it with what it read.
func TestConcurrentSettingsChangesAllHoldAgainstPostgreSQL(t *testing.T) {
	f := newFlow(t)
	ada := uuid.NewV7()
	until := f.now.Add(time.Hour)
	var wg sync.WaitGroup
	errs := make(chan error, 3)
	wg.Go(func() { _, err := f.service.SetDND(as(ada), until); errs <- err })
	wg.Go(func() {
		_, err := f.service.UpdateSettings(as(ada), preferences.SettingsChange{Level: notify.LevelAll, TimeZone: "UTC", Keywords: []string{"deploy"}})
		errs <- err
	})
	wg.Go(func() { _, err := f.service.SetAppearOffline(as(ada), true); errs <- err })
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	p, err := f.service.Preferences(as(ada))
	if err != nil || !p.DNDUntil.Equal(until) || p.Level != notify.LevelAll || !slices.Equal(p.Keywords, []string{"deploy"}) || !p.AppearOffline {
		t.Errorf("Preferences = %+v, %v; want all changes", p, err)
	}
}

// The announcement's query against the real schema: a pause that ran out
// in the interval is found, one that runs on is not.
func TestAnnouncingAvailabilityAgainstPostgreSQL(t *testing.T) {
	f := newFlow(t)
	ada, bob := uuid.NewV7(), uuid.NewV7()
	if _, err := f.service.SetDND(as(ada), f.now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.SetDND(as(bob), f.now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	start := f.now
	f.now = f.now.Add(2 * time.Minute)
	if next, err := f.service.AnnounceAvailability(t.Context(), start); err != nil || !next.Equal(f.now) {
		t.Errorf("AnnounceAvailability = %v, %v", next, err)
	}
}
