// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package deliverytest

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/delivery"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// StoreContract is what every delivery.Store holds: this package's fake
// in its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store.
func StoreContract(t *testing.T, open func(t *testing.T) delivery.Store) {
	t.Run("a choice is locked, then saved", func(t *testing.T) { choices(t, open(t)) })
	t.Run("a digest and a missed mail are claimed once and released", func(t *testing.T) { mails(t, open(t)) })
	t.Run("subscriptions are renewed, trimmed, owned and pruned", func(t *testing.T) { subscriptions(t, open(t)) })
	t.Run("a push is claimed once; the erasure takes everything", func(t *testing.T) { pushes(t, open(t)) })
	t.Run("an alert is read once by a reading of its place", func(t *testing.T) { alerts(t, open(t)) })
	t.Run("alerts are pruned and go with their person", func(t *testing.T) { alertsGo(t, open(t)) })
	t.Run("a browser gets few pushes that show nothing", func(t *testing.T) { withdrawn(t, open(t)) })
	t.Run("events only in a transaction, which keeps nothing when it fails", func(t *testing.T) { transactions(t, open(t)) })
}

// now is a time the database keeps exactly: microseconds, UTC.
var now = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

// save stores c as the service does: locked first, in one transaction.
func save(t *testing.T, s delivery.Store, c delivery.Choice) {
	t.Helper()
	err := s.InTx(t.Context(), func(ctx context.Context, tx delivery.Store) error {
		if _, err := tx.LockChoice(ctx, c.UserID, now); err != nil {
			return err
		}
		return tx.SaveChoice(ctx, c, now)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func choices(t *testing.T, s delivery.Store) {
	ctx := t.Context()
	ada, bob := uuid.NewV7(), uuid.NewV7()
	if c, err := s.ChoiceOf(ctx, ada); err != nil || c.UserID != ada || c.Push || c.DigestHour != -1 || c.PushDelay != delivery.DefaultPushDelay {
		t.Errorf("the defaults: %+v, %v", c, err)
	}
	if _, err := s.LockChoice(ctx, ada, now); err == nil {
		t.Error("a lock outside a transaction was taken")
	}
	if err := s.SaveChoice(ctx, delivery.Choice{UserID: bob, Push: true, DigestHour: -1}, now); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.ChoiceOf(ctx, bob); c.Push {
		t.Error("a choice was saved without its lock")
	}
	want := delivery.Choice{
		UserID: ada, Push: true, DigestHour: 9, AddressHash: []byte("hash"), TokenHash: []byte("token"), TokenAddress: []byte("to"),
		TokenSentAt: now, SentOn: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), MissedEvery: 15 * time.Minute,
		MissedUntil: now, PushDelay: 5 * time.Minute,
	}
	save(t, s, want)
	got, err := s.ChoiceOf(ctx, ada)
	if err != nil || !got.Push || got.DigestHour != 9 || string(got.AddressHash) != "hash" || string(got.TokenHash) != "token" ||
		string(got.TokenAddress) != "to" || !got.TokenSentAt.Equal(now) || !got.SentOn.Equal(want.SentOn) || got.MissedEvery != want.MissedEvery ||
		!got.MissedUntil.IsZero() || got.PushDelay != want.PushDelay {
		t.Errorf("saved, but the missed window, which only the claims move: %+v, %v", got, err)
	}
	if all, err := s.ChoicesOf(ctx, []uuid.UUID{ada, bob, uuid.NewV7()}); err != nil || len(all) != 1 || !all[ada].Push {
		t.Errorf("the stored ones of three: %+v, %v", all, err)
	}
	want.RefusedAt, want.RefusedAddress = now, []byte("refused")
	save(t, s, want)
	if got, err := s.ChoiceOf(ctx, ada); err != nil || !got.RefusedAt.Equal(now) || string(got.RefusedAddress) != "refused" {
		t.Errorf("a refused address: %+v, %v", got, err)
	}
	want.RefusedAt, want.RefusedAddress = time.Time{}, nil
	save(t, s, want)
	if got, err := s.ChoiceOf(ctx, ada); err != nil || !got.RefusedAt.IsZero() || got.RefusedAddress != nil {
		t.Errorf("a refusal that is over: %+v, %v", got, err)
	}
	save(t, s, delivery.Choice{UserID: bob, Push: true, DigestHour: -1, MissedEvery: time.Hour, AddressHash: []byte("bob")})
	save(t, s, delivery.Choice{UserID: uuid.NewV7(), DigestHour: 7})
	if on, err := s.DigestsOn(ctx); err != nil || len(on) != 2 {
		t.Errorf("a digest or missed mail on, with an address: %+v, %v", on, err)
	}
}

func mails(t *testing.T, s delivery.Store) {
	ctx := t.Context()
	ada, nobody := uuid.NewV7(), uuid.NewV7()
	save(t, s, delivery.Choice{UserID: ada, DigestHour: 9, AddressHash: []byte("hash")})
	day := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	if ok, err := s.ClaimDigest(ctx, ada, day); err != nil || !ok {
		t.Errorf("claim: %v, %v", ok, err)
	}
	if ok, _ := s.ClaimDigest(ctx, ada, day); ok {
		t.Error("claimed twice")
	}
	if ok, _ := s.ClaimDigest(ctx, nobody, day); ok {
		t.Error("claimed the digest of a person without a choice")
	}
	if err := s.ReleaseDigest(ctx, ada, day, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if c, err := s.ChoiceOf(ctx, ada); err != nil || !c.SentOn.IsZero() {
		t.Errorf("released: %+v, %v", c, err)
	}
	if ok, err := s.ClaimMissed(ctx, ada, now); err != nil || !ok {
		t.Errorf("claim the missed window: %v, %v", ok, err)
	}
	if ok, _ := s.ClaimMissed(ctx, ada, now); ok {
		t.Error("the missed window claimed twice")
	}
	if err := s.ReleaseMissed(ctx, ada, now, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.ChoiceOf(ctx, ada); !c.MissedUntil.Equal(now.Add(-time.Hour)) {
		t.Errorf("the missed window released: %+v", c)
	}
	// The missed windows of those using Aiyori start again, never back.
	if err := s.RestartMissed(ctx, []uuid.UUID{ada, nobody}, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.RestartMissed(ctx, []uuid.UUID{ada}, now); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.ChoiceOf(ctx, ada); !c.MissedUntil.Equal(now.Add(time.Hour)) {
		t.Errorf("restarted: %+v", c)
	}
	if all, _ := s.ChoicesOf(ctx, []uuid.UUID{nobody}); len(all) != 0 {
		t.Errorf("a restart stored a choice: %+v", all)
	}
}

func subscriptions(t *testing.T, s delivery.Store) {
	ctx := t.Context()
	ada, bob := uuid.NewV7(), uuid.NewV7()
	var first delivery.Subscription
	for i := range 3 {
		sub := delivery.Subscription{
			ID: uuid.NewV7(), UserID: ada, Endpoint: "https://push.example.org/" + string(rune('a'+i)),
			P256dh: []byte{1}, Auth: []byte{2}, CreatedAt: now.Add(time.Duration(i) * time.Minute),
		}
		saved, err := s.SavePushSubscription(ctx, sub, 2)
		if err != nil || saved.ID != sub.ID || !saved.RenewedAt.Equal(sub.CreatedAt) {
			t.Fatalf("saved: %+v, %v", saved, err)
		}
		if i == 2 {
			first = saved
		}
	}
	subs, err := s.PushSubscriptionsOf(ctx, ada)
	if err != nil || len(subs) != 2 || subs[0].Endpoint != "https://push.example.org/c" || subs[1].Endpoint != "https://push.example.org/b" {
		t.Errorf("trimmed to the newest two, newest first: %+v, %v", subs, err)
	}
	taken := delivery.Subscription{ID: uuid.NewV7(), UserID: bob, Endpoint: first.Endpoint, P256dh: []byte{3}, Auth: []byte{4}, CreatedAt: now.Add(time.Hour)}
	if _, err := s.SavePushSubscription(ctx, taken, 2); !errors.Is(err, delivery.ErrConflict) {
		t.Errorf("bob took ada's endpoint: %v", err)
	}
	again := taken
	again.UserID = ada
	renewed, err := s.SavePushSubscription(ctx, again, 2)
	if err != nil || renewed.ID != first.ID || renewed.UserID != ada ||
		!renewed.CreatedAt.Equal(first.CreatedAt) || !renewed.RenewedAt.Equal(again.CreatedAt) || renewed.P256dh[0] != 3 {
		t.Errorf("a known endpoint renewed for ada: %+v, %v", renewed, err)
	}
	if err := s.DeletePushSubscription(ctx, bob, renewed.ID); !errors.Is(err, delivery.ErrNotFound) {
		t.Errorf("bob deleted ada's: %v", err)
	}
	if err := s.DeletePushSubscription(ctx, ada, renewed.ID); err != nil {
		t.Errorf("ada's own: %v", err)
	}
	if n, err := s.PrunePushSubscriptions(ctx, now.Add(90*time.Second), 10); err != nil || n != 1 {
		t.Errorf("pruned %d, %v; one is older", n, err)
	}
	if subs, _ := s.PushSubscriptionsOf(ctx, ada); len(subs) != 0 {
		t.Errorf("ada's after the prune: %+v", subs)
	}
}

func pushes(t *testing.T, s delivery.Store) {
	ctx := t.Context()
	ada, about := uuid.NewV7(), uuid.NewV7()
	save(t, s, delivery.Choice{UserID: ada, Push: true, DigestHour: -1})
	sub := delivery.Subscription{ID: uuid.NewV7(), UserID: ada, Endpoint: "https://push.example.org/a", P256dh: []byte{1}, Auth: []byte{2}, CreatedAt: now}
	_, err := s.SavePushSubscription(ctx, sub, 2)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ClaimPush(ctx, ada, about, now); err != nil || !ok {
		t.Errorf("claim push: %v, %v", ok, err)
	}
	if ok, _ := s.ClaimPush(ctx, ada, about, now); ok {
		t.Error("pushed twice")
	}
	if n, err := s.PrunePushed(ctx, now.Add(time.Second), 10); err != nil || n != 1 {
		t.Errorf("pruned pushes %d, %v", n, err)
	}
	if ok, _ := s.ClaimPush(ctx, ada, about, now); !ok {
		t.Error("no claim after the prune")
	}
	if err := s.ReleasePush(ctx, ada, about); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.ClaimPush(ctx, ada, about, now); !ok {
		t.Error("no claim after its release")
	}
	if err := s.EraseUser(ctx, ada); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.ChoiceOf(ctx, ada); c.Push {
		t.Error("the choice outlived the erasure")
	}
	if subs, _ := s.PushSubscriptionsOf(ctx, ada); len(subs) != 0 {
		t.Errorf("subscriptions outlived the erasure: %+v", subs)
	}
	if ok, _ := s.ClaimPush(ctx, ada, about, now); !ok {
		t.Error("the record of a push outlived the erasure")
	}
}

func transactions(t *testing.T, s delivery.Store) {
	ctx := t.Context()
	ada := uuid.NewV7()
	event := notify.Event{Type: notify.SettingsChanged, Topic: notify.UserTopic(ada)}
	if err := s.Emit(ctx, event); err == nil {
		t.Error("an event outside a transaction was taken; it would go out with no change")
	}
	failed := errors.New("failed")
	err := s.InTx(ctx, func(ctx context.Context, tx delivery.Store) error {
		if _, err := tx.LockChoice(ctx, ada, now); err != nil {
			return err
		}
		if err := tx.SaveChoice(ctx, delivery.Choice{UserID: ada, Push: true, DigestHour: -1}, now); err != nil {
			return err
		}
		if err := tx.Emit(ctx, event); err != nil {
			return err
		}
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("the transaction: %v", err)
	}
	if c, _ := s.ChoiceOf(ctx, ada); c.Push {
		t.Errorf("the failed transaction's choice: %+v", c)
	}
}
