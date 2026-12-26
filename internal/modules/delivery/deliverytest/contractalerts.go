// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package deliverytest

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// alerts: the last alert of a conversation is read by a reading of its
// place that reaches it, once, and listed until it is forgotten.
func alerts(t *testing.T, s delivery.Store) {
	ctx := t.Context()
	ada, channel, thread := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	first, second, reply := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	show := func(channelID, threadID, message uuid.UUID, at time.Time) {
		t.Helper()
		if err := s.ShowAlert(ctx, delivery.Alert{UserID: ada, ChannelID: channelID, ThreadRootID: threadID, MessageID: message}, at); err != nil {
			t.Fatal(err)
		}
	}
	reading := func(name string, seen notify.Seen, at time.Time, want bool) {
		t.Helper()
		seen.UserID = ada
		got, err := s.ReadAlert(ctx, seen, at)
		if err != nil || got != want {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	listed := func(name string, want ...uuid.UUID) {
		t.Helper()
		got, err := s.AlertsRead(ctx, ada, 10)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v, %v; want %v", name, got, err, want)
		}
	}
	show(channel, uuid.UUID{}, first, now)
	show(channel, uuid.UUID{}, second, now)
	reading("read up to the alert before", notify.Seen{ChannelID: channel, UpTo: first}, now, false)
	reading("a thread of it", notify.Seen{ChannelID: channel, ThreadRootID: thread, UpTo: uuid.Max()}, now, false)
	listed("nothing read")
	reading("read", notify.Seen{ChannelID: channel, UpTo: second}, now, true)
	reading("read again", notify.Seen{ChannelID: channel, UpTo: second}, now, false)
	other := uuid.NewV7()
	show(other, thread, reply, now.Add(time.Minute))
	reading("the main view", notify.Seen{ChannelID: other, UpTo: uuid.Max()}, now, false)
	reading("the thread", notify.Seen{ChannelID: other, ThreadRootID: thread, UpTo: reply}, now.Add(time.Minute), true)
	listed("latest first", reply, second)
	if err := s.ForgetAlerts(ctx, ada, []uuid.UUID{reply}); err != nil {
		t.Fatal(err)
	}
	listed("one forgotten", second)
	show(channel, uuid.UUID{}, uuid.NewV7(), now.Add(time.Hour))
	listed("replaced by a new alert")
}

func alertsGo(t *testing.T, s delivery.Store) {
	ctx := t.Context()
	a := delivery.Alert{UserID: uuid.NewV7(), ChannelID: uuid.NewV7(), MessageID: uuid.NewV7()}
	show := func() {
		t.Helper()
		if err := s.ShowAlert(ctx, a, now); err != nil {
			t.Fatal(err)
		}
	}
	show()
	if n, err := s.PruneAlerts(ctx, now, 10); err != nil || n != 0 {
		t.Errorf("pruned %d too early, %v", n, err)
	}
	if n, err := s.PruneAlerts(ctx, now.Add(time.Second), 10); err != nil || n != 1 {
		t.Errorf("pruned %d, %v", n, err)
	}
	show()
	if err := s.EraseUser(ctx, a.UserID); err != nil {
		t.Fatal(err)
	}
	marked, err := s.ReadAlert(ctx, notify.Seen{UserID: a.UserID, ChannelID: a.ChannelID, UpTo: uuid.Max()}, now)
	if err != nil || marked {
		t.Errorf("an alert outlived the erasure: %v, %v", marked, err)
	}
}

// withdrawn: a browser that closes alerts gets WithdrawalsPerWindow, again
// once the window is over and it was opened since, and none when it was
// not opened lately.
func withdrawn(t *testing.T, s delivery.Store) {
	ctx := t.Context()
	sub := delivery.Subscription{
		ID: uuid.NewV7(), UserID: uuid.NewV7(), Endpoint: "https://push.example.org/a", P256dh: []byte{1}, Auth: []byte{2}, CreatedAt: now,
	}
	renew := func(at time.Time, withdraws bool) {
		t.Helper()
		sub.CreatedAt, sub.Withdraws = at, withdraws
		saved, err := s.SavePushSubscription(ctx, sub, 2)
		if err != nil || saved.Withdraws != withdraws {
			t.Fatalf("saved %+v, %v", saved, err)
		}
	}
	claim := func(name string, at time.Time, want bool) {
		t.Helper()
		got, err := s.ClaimWithdrawal(ctx, sub.ID, at)
		if err != nil || got != want {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	renew(now, false)
	claim("a browser that would show it", now, false)
	renew(now, true)
	for range delivery.WithdrawalsPerWindow {
		claim("within the number", now.Add(time.Hour), true)
	}
	claim("past the number", now.Add(2*time.Hour), false)
	renew(now.Add(3*time.Hour), true)
	claim("opened again, within the window", now.Add(4*time.Hour), false)
	claim("opened since, past the window", now.Add(26*time.Hour), true)
	claim("the second of the next window", now.Add(26*time.Hour), true)
	claim("past the window, not opened since", now.Add(52*time.Hour), false)
	renew(now.Add(53*time.Hour), true)
	claim("not opened lately", now.Add(53*time.Hour+delivery.WithdrawalFresh), false)
	claim("opened lately", now.Add(54*time.Hour), true)
}
