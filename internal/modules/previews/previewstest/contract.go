// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package previewstest

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/previews"
)

// StoreContract is what every previews.Store holds: this package's fake
// in its unit test and the postgres store in its integration test, so the
// fake cannot drift from the real store. open returns an empty store and
// a maker of messages it may keep previews for.
func StoreContract(t *testing.T, open func(t *testing.T) (previews.Store, func() previews.Message)) {
	t.Run("the queue: oldest first, under a lease", func(t *testing.T) { queue(t, open) })
	t.Run("shown, removed, kept through an edit, gone with the text", func(t *testing.T) { shown(t, open) })
	t.Run("previews off: a new link failed, never due, the ready ones kept", func(t *testing.T) { unfetched(t, open) })
	t.Run("lock and events only in a transaction, which keeps nothing when it fails", func(t *testing.T) { transactions(t, open) })
}

// now is a time the database keeps exactly: microseconds, UTC.
var now = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func queue(t *testing.T, open func(t *testing.T) (previews.Store, func() previews.Message)) {
	s, message := open(t)
	ctx := t.Context()
	first, second := message(), message()
	second.ThreadRootID = uuid.NewV7()
	if err := s.Replace(ctx, second, []string{"https://b.example.com"}, now.Add(time.Second), true); err != nil {
		t.Fatal(err)
	}
	if err := s.Replace(ctx, first, []string{"https://a.example.com"}, now, true); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Claim(ctx, now.Add(-time.Second), now, nil); err != nil || ok {
		t.Errorf("claimed before anything was due: %v, %v", ok, err)
	}
	if d, ok, _ := s.Claim(ctx, now.Add(2*time.Second), now.Add(time.Minute), []uuid.UUID{first.ChannelID, second.ChannelID}); ok {
		t.Errorf("claimed in a busy channel: %+v", d)
	}
	d, ok, err := s.Claim(ctx, now.Add(2*time.Second), now.Add(time.Minute), nil)
	if err != nil || !ok || d.MessageID != first.ID || d.ChannelID != first.ChannelID || d.Position != 0 ||
		d.URL != "https://a.example.com" || d.Attempts != 1 || !d.Lease.Equal(now.Add(time.Minute)) {
		t.Fatalf("the oldest due: %+v, %v, %v", d, ok, err)
	}
	next, ok, _ := s.Claim(ctx, now.Add(2*time.Second), now.Add(90*time.Second), nil)
	if !ok || next.MessageID != second.ID || next.ThreadRootID != second.ThreadRootID {
		t.Errorf("the next due, while the first is leased: %+v, %v", next, ok)
	}
	again, ok, _ := s.Claim(ctx, now.Add(time.Minute), now.Add(2*time.Minute), nil)
	if !ok || again.MessageID != first.ID || again.Attempts != 2 {
		t.Errorf("the first again once its lease ran out: %+v, %v", again, ok)
	}
	if stored, err := s.Finish(ctx, d, previews.Ready, chat.LinkPreview{Title: "A"}, nil); err != nil || stored {
		t.Errorf("finished under a lost lease: %v, %v", stored, err)
	}
	if stored, err := s.Finish(ctx, next, previews.Failed, chat.LinkPreview{}, nil); err != nil || !stored {
		t.Errorf("failed: %v, %v", stored, err)
	}
	retry := now.Add(time.Hour)
	if stored, err := s.Finish(ctx, again, previews.Pending, chat.LinkPreview{}, &retry); err != nil || !stored {
		t.Errorf("pending again: %v, %v", stored, err)
	}
	if late, ok, _ := s.Claim(ctx, retry, retry.Add(time.Minute), nil); !ok || late.MessageID != first.ID || late.Attempts != 3 {
		t.Errorf("due again at its next attempt: %+v, %v", late, ok)
	}
}

func shown(t *testing.T, open func(t *testing.T) (previews.Store, func() previews.Message)) {
	s, message := open(t)
	ctx := t.Context()
	m := message()
	links := []string{"https://a.example.com", "https://b.example.com"}
	if err := s.Replace(ctx, m, links, now, true); err != nil {
		t.Fatal(err)
	}
	for range links {
		settle(t, s)
	}
	got, err := s.Of(ctx, []uuid.UUID{m.ID, uuid.NewV7()})
	if p := got[m.ID]; err != nil || len(got) != 1 || len(p) != 1 || p[0].URL != links[0] || p[0].Position != 0 ||
		p[0].Title != links[0] || p[0].Description != "d" || p[0].SiteName != "s" {
		t.Errorf("the ready previews: %+v, %v", got, err)
	}
	if removed, err := s.Remove(ctx, m.ID, 0); err != nil || !removed {
		t.Errorf("remove: %v, %v", removed, err)
	}
	if removed, _ := s.Remove(ctx, m.ID, 0); removed {
		t.Error("removed twice")
	}
	if removed, _ := s.Remove(ctx, m.ID, 5); removed {
		t.Error("removed a position the message has not")
	}
	if err := s.Replace(ctx, m, []string{"https://c.example.com", links[0]}, now.Add(time.Hour), true); err != nil {
		t.Fatal(err)
	}
	d, ok, _ := s.Claim(ctx, now.Add(2*time.Hour), now.Add(3*time.Hour), nil)
	if !ok || d.URL != "https://c.example.com" || d.Position != 0 {
		t.Errorf("the new link: %+v, %v", d, ok)
	}
	if _, ok, _ := s.Claim(ctx, now.Add(2*time.Hour), now.Add(3*time.Hour), nil); ok {
		t.Error("the removed link was due again after an edit that kept it")
	}
	if err := s.Replace(ctx, m, nil, now, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Of(ctx, []uuid.UUID{m.ID}); len(got) != 0 {
		t.Errorf("after the links went: %+v", got)
	}
}

func unfetched(t *testing.T, open func(t *testing.T) (previews.Store, func() previews.Message)) {
	s, message := open(t)
	ctx := t.Context()
	m := message()
	if err := s.Replace(ctx, m, []string{"https://a.example.com"}, now, true); err != nil {
		t.Fatal(err)
	}
	settle(t, s)
	if err := s.Replace(ctx, m, []string{"https://a.example.com", "https://b.example.com"}, now, false); err != nil {
		t.Fatal(err)
	}
	if d, ok, _ := s.Claim(ctx, now.Add(time.Hour), now.Add(2*time.Hour), nil); ok {
		t.Errorf("a link stored with previews off was due: %+v", d)
	}
	got, err := s.Of(ctx, []uuid.UUID{m.ID})
	if p := got[m.ID]; err != nil || len(p) != 1 || p[0].URL != "https://a.example.com" {
		t.Errorf("the preview there was: %+v, %v", got, err)
	}
}

// settle claims the next due link and finishes it: the first one ready, the
// second failed.
func settle(t *testing.T, s previews.Store) {
	t.Helper()
	d, ok, err := s.Claim(t.Context(), now, now.Add(time.Minute), nil)
	if err != nil || !ok {
		t.Fatalf("claim: %v, %v", ok, err)
	}
	state := previews.Ready
	if d.Position == 1 {
		state = previews.Failed
	}
	if stored, err := s.Finish(t.Context(), d, state, chat.LinkPreview{URL: d.URL, Title: d.URL, Description: "d", SiteName: "s"}, nil); err != nil || !stored {
		t.Fatalf("finish: %v, %v", stored, err)
	}
}

func transactions(t *testing.T, open func(t *testing.T) (previews.Store, func() previews.Message)) {
	s, message := open(t)
	ctx := t.Context()
	m := message()
	event := chat.Event{Type: previews.EventPreviewed, Topic: chat.ChannelTopic(m.ChannelID)}
	if err := s.Lock(ctx, m.ID); err == nil {
		t.Error("a lock outside a transaction was taken")
	}
	if err := s.Emit(ctx, event); err == nil {
		t.Error("an event outside a transaction was taken; it would go out with no change")
	}
	failed := errors.New("failed")
	err := s.InTx(ctx, func(ctx context.Context, tx previews.Store) error {
		if err := tx.Lock(ctx, m.ID); err != nil {
			return err
		}
		if err := tx.Replace(ctx, m, []string{"https://a.example.com"}, now, true); err != nil {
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
	if _, ok, _ := s.Claim(ctx, now, now.Add(time.Minute), nil); ok {
		t.Error("the failed transaction's link is due")
	}
}
