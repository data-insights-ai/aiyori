// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliancetest

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/compliance"
)

// StoreContract is what every compliance.Store holds: this package's fake
// in its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store.
func StoreContract(t *testing.T, open func(t *testing.T) compliance.Store) {
	t.Run("the workspace's policy", func(t *testing.T) { policy(t, open(t)) })
	t.Run("a channel's own policy", func(t *testing.T) { channelPolicy(t, open(t)) })
	t.Run("deletions in progress", func(t *testing.T) { erasures(t, open(t)) })
	t.Run("who asked for a deletion, audited once, dropped only as read", func(t *testing.T) { erasureRequests(t, open(t)) })
	t.Run("events only in a transaction, which keeps nothing when it fails", func(t *testing.T) { transactions(t, open(t)) })
}

var now = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func policy(t *testing.T, s compliance.Store) {
	ctx := t.Context()
	if p, err := s.Policy(ctx); err != nil || p != compliance.DefaultPolicy {
		t.Fatalf("default: %+v, %v", p, err)
	}
	want := compliance.Policy{MessageDays: 365, NotificationReadDays: 30, NotificationDays: 90}
	for range 2 {
		if err := s.SavePolicy(ctx, want, now); err != nil {
			t.Fatal(err)
		}
	}
	if p, err := s.Policy(ctx); err != nil || p != want {
		t.Errorf("saved: %+v, %v", p, err)
	}
	if err := s.SavePolicy(ctx, compliance.Policy{NotificationReadDays: 9, NotificationDays: 5}, now); err == nil {
		t.Error("the store took read notifications kept longer than all")
	}
}

func channelPolicy(t *testing.T, s compliance.Store) {
	ctx := t.Context()
	first, second := uuid.NewV7(), uuid.NewV7()
	for _, p := range []compliance.ChannelPolicy{{ChannelID: second, MessageDays: 30}, {ChannelID: first, MessageDays: 7}} {
		if err := s.SaveChannelPolicy(ctx, p, now); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.ChannelPolicy(ctx, first); err != nil || got != (compliance.ChannelPolicy{ChannelID: first, MessageDays: 7}) {
		t.Errorf("channel: %+v, %v", got, err)
	}
	if all, err := s.ChannelPolicies(ctx); err != nil || len(all) != 2 || all[0].ChannelID != first || all[1].MessageDays != 30 {
		t.Errorf("all, by channel id: %+v, %v", all, err)
	}
	if err := s.SaveChannelPolicy(ctx, compliance.ChannelPolicy{ChannelID: first}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChannelPolicy(ctx, first); !errors.Is(err, compliance.ErrNotFound) {
		t.Errorf("a policy of 0 days is none: %v", err)
	}
	if all, _ := s.ChannelPolicies(ctx); len(all) != 1 {
		t.Errorf("after the removal: %+v", all)
	}
}

func erasures(t *testing.T, s compliance.Store) {
	ctx := t.Context()
	older, newer := uuid.NewV7(), uuid.NewV7()
	kept := map[string][]byte{"assistant": []byte(`["0192"]`)}
	if err := s.AddErasure(ctx, compliance.Erasure{UserID: newer}, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.AddErasure(ctx, compliance.Erasure{UserID: older, Kept: kept, Visitor: true}, now); err != nil {
			t.Fatal(err)
		}
	}
	pending, err := s.PendingErasures(ctx)
	if err != nil || len(pending) != 2 || pending[0].UserID != older || string(pending[0].Kept["assistant"]) != `["0192"]` ||
		!pending[0].Visitor || !pending[0].RequestedAt.Equal(now) || pending[1].UserID != newer || pending[1].Visitor {
		t.Errorf("pending, oldest first: %+v, %v", pending, err)
	}
	if err := s.FinishErasure(ctx, older); err != nil {
		t.Fatal(err)
	}
	if pending, _ := s.PendingErasures(ctx); len(pending) != 1 || pending[0].UserID != newer {
		t.Errorf("pending after finishing: %+v", pending)
	}
}

func erasureRequests(t *testing.T, s compliance.Store) {
	ctx := t.Context()
	person, first, second, key := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	later := now.Add(time.Hour + time.Microsecond)
	add := func(e compliance.Erasure, at time.Time) {
		t.Helper()
		e.UserID = person
		if err := s.AddErasure(ctx, e, at); err != nil {
			t.Fatal(err)
		}
	}
	one := func(what string, by, key uuid.UUID, at time.Time) {
		t.Helper()
		got, err := s.PendingErasures(ctx)
		if err != nil || len(got) != 1 || got[0].RequestedBy != by || got[0].RequestedKey != key || !got[0].RequestedAt.Equal(at) ||
			string(got[0].Kept["part"]) != `[1]` {
			t.Errorf("%s: %+v, %v", what, got, err)
		}
	}
	add(compliance.Erasure{RequestedBy: first, RequestedKey: key, Kept: map[string][]byte{"part": []byte(`[1]`)}}, now)
	one("asked for", first, key, now)
	add(compliance.Erasure{RequestedBy: second, Kept: map[string][]byte{"part": []byte(`[2]`)}}, later)
	one("asked for anew", second, uuid.UUID{}, later)
	if dropped, err := s.DropErasure(ctx, person, now); err != nil || dropped {
		t.Errorf("the renewed record dropped as the first: %v, %v", dropped, err)
	}
	for i, want := range []bool{true, false} {
		by, marked, err := s.MarkAudited(ctx, person, later)
		if err != nil || marked != want {
			t.Errorf("mark %d: %v, %v; want %v", i, marked, err, want)
		}
		if marked && (by.RequestedBy != second || by.RequestedKey != (uuid.UUID{}) || !by.RequestedAt.Equal(later)) {
			t.Errorf("marked %+v, want who asked last", by)
		}
	}
	add(compliance.Erasure{RequestedBy: first}, later.Add(time.Hour))
	one("asked for once audited", second, uuid.UUID{}, later)
	if dropped, err := s.DropErasure(ctx, person, later); err != nil || !dropped {
		t.Errorf("the record not dropped: %v, %v", dropped, err)
	}
	if _, marked, err := s.MarkAudited(ctx, person, later); !errors.Is(err, compliance.ErrNotFound) || marked {
		t.Errorf("a record that is gone marked: %v, %v", marked, err)
	}
}

func transactions(t *testing.T, s compliance.Store) {
	ctx := t.Context()
	event := compliance.Event{Type: compliance.RetentionUpdated, Topic: chat.PublicChannels}
	if err := s.Emit(ctx, event); err == nil {
		t.Error("an event outside a transaction was taken; it would go out with no change")
	}
	failed := errors.New("failed")
	err := s.InTx(ctx, func(ctx context.Context, tx compliance.Store) error {
		if err := tx.SavePolicy(ctx, compliance.Policy{MessageDays: 1, NotificationReadDays: 1, NotificationDays: 1}, now); err != nil {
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
	if p, _ := s.Policy(ctx); p != compliance.DefaultPolicy {
		t.Errorf("the failed transaction's policy: %+v", p)
	}
}
