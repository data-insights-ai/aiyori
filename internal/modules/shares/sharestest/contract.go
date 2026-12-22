// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package sharestest

import (
	"context"
	"encoding/binary"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/runtime/v2/batchworker"

	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/modules/shares"
)

// StoreContract is what every shares.Store holds: this package's fake in
// its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store.
func StoreContract(t *testing.T, open func(t *testing.T) shares.Store) {
	t.Run("one share per channel, invited until it connects", func(t *testing.T) { connecting(t, open(t)) })
	t.Run("deliveries: queued once, claimed under a lease, cleaned up", func(t *testing.T) { deliveries(t, open(t)) })
	t.Run("a delivery's outcome", func(t *testing.T) { outcomes(t, open(t)) })
	t.Run("the log keeps which history crossed", func(t *testing.T) { historySent(t, open(t)) })
	t.Run("an event the other side sent counts once", func(t *testing.T) { receipts(t, open(t)) })
	t.Run("a share's end takes its deliveries and receipts", func(t *testing.T) { ending(t, open(t)) })
	t.Run("events only in a transaction, which keeps nothing when it fails", func(t *testing.T) { transactions(t, open(t)) })
}

// now is a time the database keeps exactly: microseconds, UTC.
var now = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// invited is a new invitation of a channel, as the inviting side stores it.
func invited() shares.Share {
	expires := now.Add(shares.ShareCodeValidity)
	return shares.Share{
		ID: uuid.NewV7(), ChannelID: uuid.NewV7(), State: shares.ShareInvited, CodeHash: make([]byte, 32), ExpiresAt: &expires,
		SecretSalt: make([]byte, 16), CreatedBy: uuid.NewV7(), CreatedAt: now,
	}
}

func insert(t *testing.T, s shares.Store, sh shares.Share) shares.Share {
	t.Helper()
	if err := s.InsertShare(t.Context(), sh); err != nil {
		t.Fatal(err)
	}
	return sh
}

func connecting(t *testing.T, s shares.Store) {
	ctx := t.Context()
	sh := insert(t, s, invited())
	other := invited()
	other.ChannelID = sh.ChannelID
	if err := s.InsertShare(ctx, other); !errors.Is(err, shares.ErrConflict) {
		t.Errorf("a second share of the channel: %v", err)
	}
	if got, err := s.ShareOfChannel(ctx, sh.ChannelID); err != nil || got.ID != sh.ID || got.State != shares.ShareInvited || len(got.CodeHash) != 32 {
		t.Errorf("the channel's share: %+v, %v", got, err)
	}
	if _, err := s.ShareOfChannel(ctx, uuid.NewV7()); !errors.Is(err, shares.ErrNotFound) {
		t.Errorf("a channel without one: %v", err)
	}
	connected := now.Add(time.Minute)
	active := shares.Share{
		ID: sh.ID, AccountID: uuid.NewV7(), PeerURL: "https://other.example.org", PeerShareID: uuid.NewV7(), PeerName: "Other", ConnectedAt: &connected,
		PeerProtocolVersion: 2,
	}
	if err := s.ActivateShare(ctx, active); err != nil {
		t.Fatal(err)
	}
	got, err := s.ShareByID(ctx, sh.ID)
	if err != nil || got.State != shares.ShareActive || got.AccountID != active.AccountID || got.PeerURL != active.PeerURL || got.PeerProtocolVersion != 2 ||
		got.PeerShareID != active.PeerShareID || got.PeerName != "Other" || got.ConnectedAt == nil || !got.ConnectedAt.Equal(connected) ||
		got.CodeHash != nil || got.ExpiresAt != nil || len(got.SecretSalt) != 16 || got.CreatedBy != sh.CreatedBy || !got.CreatedAt.Equal(now) {
		t.Errorf("the connected share: %+v, %v", got, err)
	}
	if err := s.ActivateShare(ctx, active); !errors.Is(err, shares.ErrNotFound) {
		t.Errorf("a second connection with the spent code: %v", err)
	}
	for _, raise := range []struct{ to, want int }{{1, 2}, {3, 3}} {
		if err := s.RaisePeerProtocolVersion(ctx, sh.ID, raise.to, now); err != nil {
			t.Fatal(err)
		}
		if got, err := s.ShareByID(ctx, sh.ID); err != nil || got.PeerProtocolVersion != raise.want {
			t.Errorf("raised to %d: %d, %v; want %d", raise.to, got.PeerProtocolVersion, err, raise.want)
		}
	}
	second := insert(t, s, invited())
	if got, err := s.ShareByID(ctx, second.ID); err != nil || got.PeerProtocolVersion != 0 {
		t.Errorf("an invitation's peer version: %d, %v; want 0, none named", got.PeerProtocolVersion, err)
	}
	if all, err := s.Shares(ctx); err != nil || len(all) != 2 || all[0].ID != sh.ID || all[1].ID != second.ID {
		t.Errorf("every share, by id: %+v, %v", all, err)
	}
	if err := s.DeleteShare(ctx, sh.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ShareByID(ctx, sh.ID); !errors.Is(err, shares.ErrNotFound) {
		t.Errorf("a deleted share: %v", err)
	}
}

// queue queues a delivery of kind about subject, due at.
func queue(t *testing.T, s shares.Store, shareID uuid.UUID, kind shares.ShareDeliveryKind, subject uuid.UUID, at time.Time) uuid.UUID {
	t.Helper()
	id := uuid.NewV7()
	if err := s.QueueShareDelivery(t.Context(), shares.ShareDelivery{ID: id, ShareID: shareID, Kind: kind, SubjectID: subject, NextAttemptAt: &at}); err != nil {
		t.Fatal(err)
	}
	return id
}

func claim(t *testing.T, s shares.Store, at, leaseUntil time.Time) shares.ShareDelivery {
	t.Helper()
	d, ok, err := s.ClaimShareDelivery(t.Context(), at, leaseUntil)
	if err != nil || !ok {
		t.Fatalf("the claim at %v: %v, %v", at, ok, err)
	}
	return d
}

func deliveries(t *testing.T, s shares.Store) {
	ctx := t.Context()
	sh := insert(t, s, invited())
	message, author := uuid.NewV7(), uuid.NewV7()
	first := queue(t, s, sh.ID, shares.ShareMessage, message, now.Add(time.Minute))
	queue(t, s, sh.ID, shares.ShareAuthor, author, now.Add(2*time.Minute))
	// The same subject again while pending: the one queued is due at once.
	if again := queue(t, s, sh.ID, shares.ShareMessage, message, now); again == first {
		t.Fatal("the ids collided")
	}
	if _, ok, _ := s.ClaimShareDelivery(ctx, now.Add(-time.Second), now); ok {
		t.Error("claimed before anything was due")
	}
	d := claim(t, s, now, now.Add(time.Hour))
	if d.ID != first || d.ShareID != sh.ID || d.Kind != shares.ShareMessage || d.SubjectID != message || d.Attempts != 1 ||
		d.Status != egress.DeliveryPending || !d.NextAttemptAt.Equal(now.Add(time.Hour)) || !d.CreatedAt.Equal(now.Add(time.Minute)) || !d.UpdatedAt.Equal(now) {
		t.Errorf("the message, due again at once: %+v", d)
	}
	if next := claim(t, s, now.Add(3*time.Minute), now.Add(time.Hour)); next.Kind != shares.ShareAuthor || next.SubjectID != author {
		t.Errorf("the author, while the message is leased: %+v", next)
	}
	if _, ok, _ := s.ClaimShareDelivery(ctx, now.Add(3*time.Minute), now.Add(time.Hour)); ok {
		t.Error("claimed a leased delivery")
	}
	// A change while the message is in flight ends its lease.
	queue(t, s, sh.ID, shares.ShareMessage, message, now.Add(4*time.Minute))
	if again := claim(t, s, now.Add(4*time.Minute), now.Add(2*time.Hour)); again.ID != first || again.Attempts != 2 {
		t.Errorf("the message after the change: %+v", again)
	}
	if err := s.FinishShareDelivery(ctx, d, *d.NextAttemptAt); !errors.Is(err, batchworker.ErrLeaseLost) {
		t.Errorf("an outcome under the ended lease: %v", err)
	}
}

func outcomes(t *testing.T, s shares.Store) {
	ctx := t.Context()
	sh := insert(t, s, invited())
	queue(t, s, sh.ID, shares.ShareMessage, uuid.NewV7(), now)
	queue(t, s, sh.ID, shares.ShareMessage, uuid.NewV7(), now.Add(time.Second))
	failed, delivered := claim(t, s, now.Add(time.Second), now.Add(time.Hour)), claim(t, s, now.Add(time.Second), now.Add(time.Hour))
	lease := now.Add(time.Hour)
	failed.Status, failed.StatusCode, failed.Error, failed.NextAttemptAt, failed.UpdatedAt = egress.DeliveryFailed, 502, "bad gateway", nil, now.Add(time.Minute)
	failed.CreatedAt = now.Add(time.Hour) // what an outcome does not change
	if err := s.FinishShareDelivery(ctx, failed, lease); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishShareDelivery(ctx, failed, lease); !errors.Is(err, batchworker.ErrLeaseLost) {
		t.Errorf("a second outcome: %v", err)
	}
	delivered.Status, delivered.NextAttemptAt, delivered.UpdatedAt = egress.DeliveryDelivered, nil, now.Add(time.Minute)
	if err := s.FinishShareDelivery(ctx, delivered, lease); err != nil {
		t.Fatal(err)
	}
	queue(t, s, sh.ID, shares.ShareMessage, uuid.NewV7(), now.Add(2*time.Second))
	waiting := claim(t, s, now.Add(2*time.Second), lease)
	later := now.Add(3 * time.Hour)
	// A wait gives its attempt back.
	waiting.Attempts, waiting.Error, waiting.NextAttemptAt, waiting.UpdatedAt = waiting.Attempts-1, shares.WaitingForUpdate, &later, now.Add(time.Minute)
	if err := s.FinishShareDelivery(ctx, waiting, lease); err != nil {
		t.Fatal(err)
	}
	failedN, waitingN, err := s.ShareDeliveryCounts(ctx, sh.ID)
	if err != nil || failedN != 1 || waitingN != 1 {
		t.Errorf("failed %d, waiting %d, %v; want 1 and 1", failedN, waitingN, err)
	}
	woken := now.Add(5 * time.Second)
	if err := s.RaisePeerProtocolVersion(ctx, sh.ID, 2, woken); err != nil {
		t.Fatal(err)
	}
	pending := queue(t, s, sh.ID, shares.ShareAuthor, uuid.NewV7(), now)
	if n, err := s.DeleteShareDeliveriesBefore(ctx, now.Add(2*time.Second)); err != nil || n != 2 {
		t.Errorf("the finished ones deleted: %d, %v", n, err)
	}
	if d := claim(t, s, now, now.Add(time.Hour)); d.ID != pending {
		t.Errorf("the pending one stays: %+v", d)
	}
	if d := claim(t, s, woken, now.Add(time.Hour)); d.ID != waiting.ID || d.Attempts != 1 {
		t.Errorf("the waiting one, due once the version rose, its attempt given back: %+v", d)
	}
	if err := s.RaisePeerProtocolVersion(ctx, sh.ID, 3, woken); err != nil {
		t.Fatal(err)
	}
	if d, ok, err := s.ClaimShareDelivery(ctx, woken, now.Add(time.Hour)); err != nil || ok {
		t.Errorf("a rise woke a delivery under its lease: %+v, %v", d, err)
	}
	if err := s.FinishShareDelivery(ctx, shares.ShareDelivery{ID: uuid.NewV7(), Status: egress.DeliveryDelivered}, lease); err != nil {
		t.Errorf("the outcome of a delivery that is gone: %v", err)
	}
}

// historySent: a message older than its share stays in the log as sent
// for as long as the share lasts; one written after it goes at its time.
func historySent(t *testing.T, s shares.Store) {
	ctx := t.Context()
	sh := insert(t, s, invited())
	connected := now.Add(time.Minute)
	if err := s.ActivateShare(ctx, shares.Share{
		ID: sh.ID, AccountID: uuid.NewV7(), PeerURL: "https://other.example.org", PeerShareID: uuid.NewV7(), PeerName: "Other", ConnectedAt: &connected,
	}); err != nil {
		t.Fatal(err)
	}
	older, later, failed := IDAt(connected.Add(-time.Second)), IDAt(connected.Add(time.Second)), IDAt(connected.Add(-2*time.Second))
	lease := now.Add(time.Hour)
	for id, status := range map[uuid.UUID]egress.DeliveryStatus{older: egress.DeliveryDelivered, later: egress.DeliveryDelivered, failed: egress.DeliveryFailed} {
		if sent, err := s.ShareMessageSent(ctx, sh.ID, id); err != nil || sent {
			t.Errorf("before it was sent: %t, %v", sent, err)
		}
		queue(t, s, sh.ID, shares.ShareMessage, id, now)
		d := claim(t, s, now, lease)
		d.Status, d.NextAttemptAt, d.UpdatedAt = status, nil, now
		if err := s.FinishShareDelivery(ctx, d, lease); err != nil {
			t.Fatal(err)
		}
		if sent, err := s.ShareMessageSent(ctx, sh.ID, id); err != nil || sent != (status == egress.DeliveryDelivered) {
			t.Errorf("after it was %s: %t, %v", status, sent, err)
		}
	}
	if n, err := s.DeleteShareDeliveriesBefore(ctx, now.Add(time.Hour)); err != nil || n != 2 {
		t.Errorf("dropped from the log: %d, %v; want the later and the failed one", n, err)
	}
	if sent, err := s.ShareMessageSent(ctx, sh.ID, older); err != nil || !sent {
		t.Errorf("the history that crossed: %t, %v", sent, err)
	}
	if sent, _ := s.ShareMessageSent(ctx, uuid.NewV7(), older); sent {
		t.Error("sent by another share")
	}
}

// IDAt is a UUIDv7 of the time t, as a message written then has.
func IDAt(t time.Time) uuid.UUID {
	id := uuid.NewV7()
	ms := binary.BigEndian.AppendUint64(nil, uint64(t.UnixMilli())) //nolint:gosec // a time after 1970
	copy(id[:6], ms[2:])
	return id
}

func receipts(t *testing.T, s shares.Store) {
	ctx := t.Context()
	sh := insert(t, s, invited())
	event := uuid.NewV7()
	if fresh, err := s.ReceiveShareEvent(ctx, sh.ID, event, now); err != nil || !fresh {
		t.Errorf("the first time: %v, %v", fresh, err)
	}
	if fresh, err := s.ReceiveShareEvent(ctx, sh.ID, event, now.Add(time.Minute)); err != nil || fresh {
		t.Errorf("the second time: %v, %v", fresh, err)
	}
	if _, err := s.ReceiveShareEvent(ctx, sh.ID, uuid.NewV7(), now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n, err := s.DeleteShareReceiptsBefore(ctx, now.Add(time.Minute)); err != nil || n != 1 {
		t.Errorf("forgotten: %d, %v", n, err)
	}
	if fresh, _ := s.ReceiveShareEvent(ctx, sh.ID, event, now.Add(2*time.Hour)); !fresh {
		t.Error("a forgotten id is new again")
	}
	if _, err := s.ReceiveShareEvent(ctx, uuid.NewV7(), uuid.NewV7(), now); err == nil {
		t.Error("a receipt of no share was kept")
	}
}

func ending(t *testing.T, s shares.Store) {
	ctx := t.Context()
	sh := insert(t, s, invited())
	queue(t, s, sh.ID, shares.ShareMessage, uuid.NewV7(), now)
	event := uuid.NewV7()
	if _, err := s.ReceiveShareEvent(ctx, sh.ID, event, now); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteShare(ctx, sh.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.ClaimShareDelivery(ctx, now, now.Add(time.Hour)); ok {
		t.Error("a delivery of an ended share is due")
	}
	at := now
	delivery := shares.ShareDelivery{ID: uuid.NewV7(), ShareID: sh.ID, Kind: shares.ShareMessage, SubjectID: uuid.NewV7(), NextAttemptAt: &at}
	err := s.QueueShareDelivery(ctx, delivery)
	if err == nil {
		t.Error("a delivery of an ended share was queued")
	}
	again := insert(t, s, shares.Share{
		ID: sh.ID, ChannelID: sh.ChannelID, State: sh.State, CodeHash: sh.CodeHash, SecretSalt: sh.SecretSalt, CreatedBy: sh.CreatedBy, CreatedAt: now,
	})
	if fresh, _ := s.ReceiveShareEvent(ctx, again.ID, event, now); !fresh {
		t.Error("the ended share's receipt outlived it")
	}
}

func transactions(t *testing.T, s shares.Store) {
	ctx := t.Context()
	sh := invited()
	if err := s.Emit(ctx, sh.ChannelID); err == nil {
		t.Error("an event outside a transaction was taken; it would go out with no change")
	}
	failed := errors.New("failed")
	err := s.InTx(ctx, func(ctx context.Context, tx shares.Store) error {
		if err := tx.InsertShare(ctx, sh); err != nil {
			return err
		}
		if err := tx.Emit(ctx, sh.ChannelID); err != nil {
			return err
		}
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatalf("the transaction: %v", err)
	}
	if _, err := s.ShareByID(ctx, sh.ID); !errors.Is(err, shares.ErrNotFound) {
		t.Errorf("the failed transaction's share: %v", err)
	}
}
